//go:build windows

package main

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Camada HID genérica. A indexação dos bytes segue a convenção do hidapi
// (usada pelo HeadsetControl, rivalcfg, etc.): na escrita o 1º byte é o
// Report ID (0 = sem ID); na leitura o byte 0 é removido quando o
// dispositivo não usa Report IDs. Assim as "receitas" portadas desses
// projetos funcionam com os mesmos índices.

var errTimeout = errors.New("timeout")

type hidInfo struct {
	Path         string `json:"path"`
	VID          uint16 `json:"vid"`
	PID          uint16 `json:"pid"`
	UsagePage    uint16 `json:"usagePage"`
	Usage        uint16 `json:"usage"`
	InLen        int    `json:"inLen"`
	OutLen       int    `json:"outLen"`
	FeatLen      int    `json:"featLen"`
	Interface    int    `json:"interface"` // -1 = desconhecido
	Collection   int    `json:"collection"`
	Product      string `json:"product"`
	Manufacturer string `json:"manufacturer"`
	InputValCaps int    `json:"-"`
	FeatValCaps  int    `json:"-"`
}

func (h hidInfo) Key() string { return fmt.Sprintf("%04X:%04X", h.VID, h.PID) }

// isVendorPage: páginas de uso definidas pelo fabricante. Além do intervalo
// oficial 0xFF00-0xFFFF, vários receptores baratos usam páginas fora do
// padrão (ex.: 0xF100 no Havit Fuxi-H3). 0xF1D0 é FIDO, não conta.
func isVendorPage(p uint16) bool {
	return p >= 0xFF00 || (p > 0xFF && p != 0xF1D0)
}

var (
	reMI  = regexp.MustCompile(`(?i)&mi_([0-9a-f]{2})`)
	reCol = regexp.MustCompile(`(?i)&col([0-9a-f]{2})`)
)

func openHid(path string, access uint32, flags uint32) (syscall.Handle, error) {
	return syscall.CreateFile(u16(path), access, FILE_SHARE_READ|FILE_SHARE_WRITE, nil, OPEN_EXISTING, flags, 0)
}

func hidStrings(h syscall.Handle, proc *syscall.LazyProc) string {
	ps := make([]uint16, 128)
	if r, _, _ := proc.Call(uintptr(h), uintptr(unsafe.Pointer(&ps[0])), uintptr(len(ps)*2)); r != 0 {
		return strings.TrimSpace(syscall.UTF16ToString(ps))
	}
	return ""
}

func hidEnumerate() []hidInfo {
	var g GUID
	pHidD_GetHidGuid.Call(uintptr(unsafe.Pointer(&g)))
	var out []hidInfo
	for _, it := range interfacePaths(&g) {
		h, err := openHid(it.path, 0, 0)
		if err != nil {
			continue
		}
		info := hidInfo{Path: it.path, Interface: -1}
		if m := reMI.FindStringSubmatch(it.path); m != nil {
			v, _ := strconv.ParseInt(m[1], 16, 32)
			info.Interface = int(v)
		} else {
			info.Interface = 0 // dispositivo com uma só interface
		}
		if m := reCol.FindStringSubmatch(it.path); m != nil {
			v, _ := strconv.ParseInt(m[1], 16, 32)
			info.Collection = int(v)
		}
		var a HIDD_ATTRIBUTES
		a.Size = uint32(unsafe.Sizeof(a))
		if r, _, _ := pHidD_GetAttributes.Call(uintptr(h), uintptr(unsafe.Pointer(&a))); r != 0 {
			info.VID, info.PID = a.VendorID, a.ProductID
		}
		if caps, ok := hidCaps(h); ok {
			info.UsagePage, info.Usage = caps.UsagePage, caps.Usage
			info.InLen, info.OutLen, info.FeatLen = int(caps.InputReportByteLength), int(caps.OutputReportByteLength), int(caps.FeatureReportByteLength)
			info.InputValCaps, info.FeatValCaps = int(caps.NumberInputValueCaps), int(caps.NumberFeatureValueCaps)
		}
		info.Product = hidStrings(h, pHidD_GetProductString)
		info.Manufacturer = hidStrings(h, pHidD_GetManufacturerStr)
		syscall.CloseHandle(h)
		out = append(out, info)
	}
	return out
}

func hidCaps(h syscall.Handle) (HIDP_CAPS, bool) {
	var caps HIDP_CAPS
	var pp uintptr
	if r, _, _ := pHidD_GetPreparsedData.Call(uintptr(h), uintptr(unsafe.Pointer(&pp))); r == 0 {
		return caps, false
	}
	defer pHidD_FreePreparsedData.Call(pp)
	st, _, _ := pHidP_GetCaps.Call(pp, uintptr(unsafe.Pointer(&caps)))
	return caps, uint32(st) == HIDP_STATUS_SUCCESS
}

// ---------- dispositivo aberto ----------

type hidDev struct {
	info     hidInfo
	h        syscall.Handle
	evR, evW uintptr
	inLen    int
	canRW    bool
	// no heap: o kernel escreve neles de forma assíncrona
	ovR, ovW OVERLAPPED
	rbuf     [1024]byte
	wbuf     [1024]byte
}

func newEvent() uintptr {
	h, _, _ := pCreateEventW.Call(0, 1, 0, 0) // manual-reset
	return h
}

// openHidDev abre para leitura/escrita; se o Windows negar (mouse/teclado),
// abre sem acesso — ainda permite feature reports.
func openHidDev(info hidInfo) (*hidDev, error) {
	d := &hidDev{info: info, inLen: info.InLen}
	h, err := openHid(info.Path, GENERIC_READ|GENERIC_WRITE, FILE_FLAG_OVERLAPPED)
	if err == nil {
		d.canRW = true
	} else {
		h, err = openHid(info.Path, 0, FILE_FLAG_OVERLAPPED)
		if err != nil {
			return nil, err
		}
	}
	d.h = h
	d.evR, d.evW = newEvent(), newEvent()
	if d.inLen <= 0 || d.inLen > len(d.rbuf) {
		d.inLen = 64
	}
	return d, nil
}

func (d *hidDev) Close() {
	syscall.CloseHandle(d.h)
	syscall.CloseHandle(syscall.Handle(d.evR))
	syscall.CloseHandle(syscall.Handle(d.evW))
}

func (d *hidDev) io(proc *syscall.LazyProc, ov *OVERLAPPED, ev uintptr, buf []byte, ms uint32) (int, error) {
	*ov = OVERLAPPED{HEvent: ev}
	pResetEvent.Call(ev)
	r, _, e := proc.Call(uintptr(d.h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, uintptr(unsafe.Pointer(ov)))
	if r == 0 {
		if e != syscall.Errno(ERROR_IO_PENDING) {
			return 0, e
		}
		w, _ := syscall.WaitForSingleObject(syscall.Handle(ev), ms)
		if w != WAIT_OBJECT_0 {
			pCancelIo.Call(uintptr(d.h))
			var n uint32
			pGetOverlappedResult.Call(uintptr(d.h), uintptr(unsafe.Pointer(ov)), uintptr(unsafe.Pointer(&n)), 1)
			return 0, errTimeout
		}
	}
	var n uint32
	r, _, e = pGetOverlappedResult.Call(uintptr(d.h), uintptr(unsafe.Pointer(ov)), uintptr(unsafe.Pointer(&n)), 0)
	if r == 0 {
		return 0, e
	}
	return int(n), nil
}

func (d *hidDev) flush() { pHidD_FlushQueue.Call(uintptr(d.h)) }

// readRaw devolve o relatório como o Windows entrega (byte 0 = Report ID).
func (d *hidDev) readRaw(timeout time.Duration) ([]byte, error) {
	if !d.canRW {
		return nil, errors.New("coleção não pode ser lida (uso exclusivo do Windows)")
	}
	buf := d.rbuf[:d.inLen]
	n, err := d.io(pReadFile, &d.ovR, d.evR, buf, uint32(timeout/time.Millisecond)+1)
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), buf[:n]...), nil
}

// stripID aplica a convenção do hidapi: remove o byte 0 quando ele é 0.
func stripID(raw []byte) []byte {
	if len(raw) > 0 && raw[0] == 0 {
		return raw[1:]
	}
	return raw
}

// write estilo hidapi: data[0] = Report ID; completa até o tamanho do relatório.
func (d *hidDev) write(data []byte) error {
	if !d.canRW {
		return errors.New("coleção não pode ser escrita")
	}
	n := d.info.OutLen
	if n <= 0 {
		return errors.New("coleção sem relatório de saída")
	}
	w := d.wbuf[:n]
	for i := range w {
		w[i] = 0
	}
	copy(w, data)
	_, err := d.io(pWriteFile, &d.ovW, d.evW, w, 1000)
	return err
}

func (d *hidDev) setFeature(data []byte) error {
	n := d.info.FeatLen
	if n <= 0 {
		return errors.New("coleção sem feature report")
	}
	w := make([]byte, n)
	copy(w, data)
	r, _, e := pHidD_SetFeature.Call(uintptr(d.h), uintptr(unsafe.Pointer(&w[0])), uintptr(n))
	if r == 0 {
		return fmt.Errorf("SetFeature: %v", e)
	}
	return nil
}

// getFeature devolve o relatório com o Report ID no byte 0 (como o hidapi).
func (d *hidDev) getFeature(id byte) ([]byte, error) {
	n := d.info.FeatLen
	if n <= 0 {
		return nil, errors.New("coleção sem feature report")
	}
	b := make([]byte, n)
	b[0] = id
	r, _, e := pHidD_GetFeature.Call(uintptr(d.h), uintptr(unsafe.Pointer(&b[0])), uintptr(n))
	if r == 0 {
		return nil, fmt.Errorf("GetFeature: %v", e)
	}
	return b, nil
}

func (d *hidDev) getInputReport(id byte) ([]byte, error) {
	n := d.info.InLen
	if n <= 0 {
		return nil, errors.New("coleção sem input report")
	}
	b := make([]byte, n)
	b[0] = id
	r, _, e := pHidD_GetInputReport.Call(uintptr(d.h), uintptr(unsafe.Pointer(&b[0])), uintptr(n))
	if r == 0 {
		return nil, fmt.Errorf("GetInputReport: %v", e)
	}
	return b, nil
}

// ---------- Value caps (para leitura padrão de bateria) ----------

const (
	HidP_Input   = 0
	HidP_Feature = 2
)

type valueCap struct {
	UsagePage  uint16
	ReportID   byte
	Link       uint16
	Usage      uint16
	LogicalMin int32
	LogicalMax int32
	BitSize    uint16
}

const valueCapsSize = 72 // sizeof(HIDP_VALUE_CAPS)

func valueCaps(pp uintptr, reportType uintptr, count int) []valueCap {
	if count <= 0 {
		return nil
	}
	buf := make([]byte, valueCapsSize*count)
	n := uint16(count)
	st, _, _ := pHidP_GetValueCaps.Call(reportType, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)), pp)
	if uint32(st) != HIDP_STATUS_SUCCESS {
		return nil
	}
	le16 := func(b []byte) uint16 { return uint16(b[0]) | uint16(b[1])<<8 }
	le32 := func(b []byte) int32 {
		return int32(uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24)
	}
	var out []valueCap
	for i := 0; i < int(n); i++ {
		c := buf[i*valueCapsSize : (i+1)*valueCapsSize]
		out = append(out, valueCap{
			UsagePage: le16(c[0:]), ReportID: c[2], Link: le16(c[6:]),
			BitSize: le16(c[18:]), LogicalMin: le32(c[40:]), LogicalMax: le32(c[44:]),
			Usage: le16(c[56:]), // NotRange.Usage == Range.UsageMin
		})
	}
	return out
}

func hexs(b []byte) string {
	var sb strings.Builder
	for i, x := range b {
		if i > 0 {
			sb.WriteByte(' ')
		}
		fmt.Fprintf(&sb, "%02X", x)
	}
	return sb.String()
}
