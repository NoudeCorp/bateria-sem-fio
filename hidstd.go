//go:build windows

package main

import (
	"fmt"
	"time"
	"unsafe"
)

// Leitura de bateria pelo PADRÃO HID: alguns receptores/periféricos
// declaram no descritor um campo "Battery Strength" (Generic Device
// Controls 0x06/0x20) ou do "Battery System" (página 0x85). É o mesmo
// mecanismo que o Linux usa automaticamente. Não depende da marca.

type stdBatUsage struct {
	page, usage uint16
	desc        string
}

var stdBatteryUsages = []stdBatUsage{
	{0x06, 0x20, "Battery Strength"},
	{0x85, 0x65, "AbsoluteStateOfCharge"},
	{0x85, 0x64, "RelativeStateOfCharge"},
	{0x85, 0x66, "RemainingCapacity"},
}

func (d *hidDev) preparsed() (uintptr, bool) {
	var pp uintptr
	r, _, _ := pHidD_GetPreparsedData.Call(uintptr(d.h), uintptr(unsafe.Pointer(&pp)))
	return pp, r != 0
}

func usageValue(pp uintptr, reportType uintptr, c valueCap, report []byte) (uint32, bool) {
	var v uint32
	st, _, _ := pHidP_GetUsageValue.Call(reportType, uintptr(c.UsagePage), uintptr(c.Link), uintptr(c.Usage),
		uintptr(unsafe.Pointer(&v)), pp, uintptr(unsafe.Pointer(&report[0])), uintptr(len(report)))
	return v, uint32(st) == HIDP_STATUS_SUCCESS
}

type stdBatResult struct {
	Found   []string `json:"found"`   // campos de bateria declarados
	Level   int      `json:"level"`   // -1 se não leu
	Details []string `json:"details"` // passos/erros
}

// readStdBattery tenta ler os campos padrão de bateria de uma coleção.
func readStdBattery(h hidInfo, listen time.Duration) stdBatResult {
	res := stdBatResult{Level: -1}
	if h.InputValCaps == 0 && h.FeatValCaps == 0 {
		return res
	}
	dev, err := openHidDev(h)
	if err != nil {
		res.Details = append(res.Details, "não abriu: "+err.Error())
		return res
	}
	defer dev.Close()
	pp, ok := dev.preparsed()
	if !ok {
		return res
	}
	defer pHidD_FreePreparsedData.Call(pp)

	isBat := func(c valueCap) (stdBatUsage, bool) {
		for _, u := range stdBatteryUsages {
			if c.UsagePage == u.page && c.Usage == u.usage {
				return u, true
			}
		}
		return stdBatUsage{}, false
	}
	toPct := func(c valueCap, v uint32) int {
		max := c.LogicalMax
		if max <= 0 {
			max = 100
		}
		p := int(int64(v) * 100 / int64(max))
		if p > 100 {
			p = 100
		}
		return p
	}

	for _, c := range valueCaps(pp, HidP_Feature, h.FeatValCaps) {
		u, ok := isBat(c)
		if !ok {
			continue
		}
		res.Found = append(res.Found, fmt.Sprintf("%s (feature, report %d, 0..%d)", u.desc, c.ReportID, c.LogicalMax))
		rep, err := dev.getFeature(c.ReportID)
		if err != nil {
			res.Details = append(res.Details, err.Error())
			continue
		}
		if v, ok := usageValue(pp, HidP_Feature, c, rep); ok && v > 0 {
			res.Level = toPct(c, v)
			res.Details = append(res.Details, fmt.Sprintf("%s = %d [%s]", u.desc, v, hexs(rep)))
			return res
		}
	}
	for _, c := range valueCaps(pp, HidP_Input, h.InputValCaps) {
		u, ok := isBat(c)
		if !ok {
			continue
		}
		res.Found = append(res.Found, fmt.Sprintf("%s (input, report %d, 0..%d)", u.desc, c.ReportID, c.LogicalMax))
		rep, err := dev.getInputReport(c.ReportID)
		if err == nil {
			if v, ok := usageValue(pp, HidP_Input, c, rep); ok && v > 0 {
				res.Level = toPct(c, v)
				res.Details = append(res.Details, fmt.Sprintf("%s = %d [%s]", u.desc, v, hexs(rep)))
				return res
			}
		} else {
			res.Details = append(res.Details, err.Error())
		}
		// alguns só enviam o relatório periodicamente: escuta um pouco
		if listen > 0 && dev.canRW {
			deadline := time.Now().Add(listen)
			for time.Now().Before(deadline) {
				raw, err := dev.readRaw(time.Until(deadline))
				if err != nil {
					break
				}
				if c.ReportID != 0 && raw[0] != c.ReportID {
					continue
				}
				if v, ok := usageValue(pp, HidP_Input, c, raw); ok && v > 0 {
					res.Level = toPct(c, v)
					res.Details = append(res.Details, fmt.Sprintf("%s = %d (escutado) [%s]", u.desc, v, hexs(raw)))
					return res
				}
			}
		}
	}
	return res
}

func scanStdHID(hids []hidInfo) []Device {
	var out []Device
	seen := map[string]bool{}
	for _, h := range hids {
		if h.InputValCaps == 0 && h.FeatValCaps == 0 {
			continue
		}
		if seen[h.Key()] {
			continue
		}
		r := readStdBattery(h, 800*time.Millisecond)
		if len(r.Found) == 0 {
			continue
		}
		noteHandled(h.Key(), "Bateria HID padrão")
		if r.Level < 0 {
			noteResult(h.Key(), fmt.Sprintf("campo padrão de bateria declarado mas sem valor: %v %v", r.Found, r.Details))
			continue
		}
		seen[h.Key()] = true
		name := h.Product
		if name == "" {
			name = "Dispositivo " + h.Key()
		}
		noteResult(h.Key(), fmt.Sprintf("bateria padrão: %d%% %v", r.Level, r.Details))
		out = append(out, Device{Key: "std:" + h.Key(), Name: name, Kind: kindFromHID(h), Source: "HID padrão",
			Level: r.Level, Connected: true})
	}
	return out
}

func kindFromHID(h hidInfo) string {
	if k := kindFromName(h.Product); k != "" {
		return k
	}
	if h.UsagePage == 0x01 {
		switch h.Usage {
		case 0x02:
			return "Mouse"
		case 0x06:
			return "Teclado"
		case 0x04, 0x05:
			return "Gamepad"
		}
	}
	if h.UsagePage == 0x0B || h.UsagePage == 0x0C {
		return "Headset"
	}
	return ""
}
