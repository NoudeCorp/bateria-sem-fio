//go:build windows

package main

import (
	"encoding/binary"
	"fmt"
	"regexp"
	"strings"
	"syscall"
	"unsafe"
)

// Propriedade que o próprio Windows usa em Configurações > Bluetooth para
// mostrar a % de bateria (Windows 10 1809+). Funciona para fones, mouses e
// teclados Bluetooth clássicos (HFP) e BLE.
var devpkeyBluetoothBattery = DEVPROPKEY{mustGUID("104EA319-6EE2-4701-BD47-8DDBF425BBE5"), 2}

// "Está conectado" (booleano) – presente nos nós de dispositivos Bluetooth.
var devpkeyDeviceIsConnected = DEVPROPKEY{mustGUID("83DA6326-97A6-4088-9453-A1923F573B29"), 15}

var devpkeyFriendlyName = DEVPROPKEY{mustGUID("A45C254E-DF1C-4EFD-8020-67D146A850E0"), 14}
var devpkeyDeviceDesc = DEVPROPKEY{mustGUID("A45C254E-DF1C-4EFD-8020-67D146A850E0"), 2}

var guidBatteryService = mustGUID("0000180F-0000-1000-8000-00805F9B34FB")

func enumDevices(guid *GUID, flags uint32, fn func(set uintptr, data *SP_DEVINFO_DATA)) {
	set, _, _ := pSetupDiGetClassDevsW.Call(uintptr(unsafe.Pointer(guid)), 0, 0, uintptr(flags))
	if set == INVALID_HANDLE_VALUE || set == 0 {
		return
	}
	defer pSetupDiDestroyList.Call(set)
	for i := uint32(0); ; i++ {
		var d SP_DEVINFO_DATA
		d.CbSize = uint32(unsafe.Sizeof(d))
		r, _, _ := pSetupDiEnumDeviceInfo.Call(set, uintptr(i), uintptr(unsafe.Pointer(&d)))
		if r == 0 {
			break
		}
		fn(set, &d)
	}
}

func devProp(set uintptr, d *SP_DEVINFO_DATA, key *DEVPROPKEY) (uint32, []byte, bool) {
	var typ, req uint32
	buf := make([]byte, 1024)
	r, _, _ := pSetupDiGetDevicePropW.Call(set, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(key)),
		uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)),
		uintptr(unsafe.Pointer(&req)), 0)
	if r == 0 {
		return 0, nil, false
	}
	if int(req) < len(buf) {
		buf = buf[:req]
	}
	return typ, buf, true
}

func devPropString(set uintptr, d *SP_DEVINFO_DATA, key *DEVPROPKEY) string {
	typ, b, ok := devProp(set, d, key)
	if !ok || typ != DEVPROP_TYPE_STRING || len(b) < 2 {
		return ""
	}
	u := unsafe.Slice((*uint16)(unsafe.Pointer(&b[0])), len(b)/2)
	return strings.TrimSpace(syscall.UTF16ToString(u))
}

func devInstanceID(set uintptr, d *SP_DEVINFO_DATA) string {
	buf := make([]uint16, 512)
	var req uint32
	r, _, _ := pSetupDiGetInstanceIdW.Call(set, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)), uintptr(unsafe.Pointer(&req)))
	if r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

var (
	reAddr1 = regexp.MustCompile(`DEV_([0-9A-F]{12})(\\|$)`)
	reAddr2 = regexp.MustCompile(`_([0-9A-F]{12})\\`)
	reAddr3 = regexp.MustCompile(`&([0-9A-F]{12})_C[0-9A-F]+$`)
)

// extrai o endereço Bluetooth do ID de instância do Windows
func btAddrFromInstance(id string) string {
	id = strings.ToUpper(id)
	for _, re := range []*regexp.Regexp{reAddr1, reAddr2, reAddr3} {
		if m := re.FindStringSubmatch(id); m != nil {
			return m[1]
		}
	}
	return ""
}

type btNode struct {
	id, name           string
	battery            int
	hasConn, connected bool
	cod                uint32
}

// Classe do dispositivo Bluetooth clássico (diz se é fone, mouse, teclado...)
var devpkeyBluetoothClassOfDevice = DEVPROPKEY{mustGUID("2BD67D8B-8BEB-48D5-87E0-6CDA3428040A"), 10}

const DEVPROP_TYPE_UINT32 = 0x07

func kindFromCoD(cod uint32) string {
	major := (cod >> 8) & 0x1F
	minor := (cod >> 2) & 0x3F
	switch major {
	case 0x04: // Áudio/Vídeo
		return "Headset"
	case 0x05: // Periférico
		switch (minor >> 4) & 0x3 {
		case 1:
			return "Teclado"
		case 2:
			return "Mouse"
		}
		switch minor & 0x0F {
		case 1, 2:
			return "Gamepad"
		}
	}
	return ""
}

func kindFromServices(id string) string {
	up := strings.ToUpper(id)
	for _, svc := range []string{"{0000111E", "{0000110B", "{00001108", "{0000111F", "{0000110D"} {
		if strings.Contains(up, svc) {
			return "Headset"
		}
	}
	return ""
}

func kindFromName(name string) string {
	l := strings.ToLower(name)
	has := func(ws ...string) bool {
		for _, w := range ws {
			if strings.Contains(l, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("mouse", "mx master", "mx anywhere", "trackball", "g305", "g502", "g703", "g903", "viper", "deathadder", "basilisk"):
		return "Mouse"
	case has("keyboard", "teclado", "keys", "k380", "k780", "keychron"):
		return "Teclado"
	case has("controller", "gamepad", "xbox", "dualsense", "dualshock", "joy-con", "8bitdo", "controle"):
		return "Gamepad"
	case has("headset", "headphone", "earbud", "buds", "fone", "airpods", "wh-", "wf-", "tune", "jbl", "qcy",
		"edifier", "soundcore", "beats", "bose", "sony", "jabra", "cloud", "arctis", "audio"):
		return "Headset"
	}
	return ""
}

func scanBluetooth() []Device {
	groups := map[string][]btNode{}
	var order []string

	enumDevices(nil, DIGCF_ALLCLASSES|DIGCF_PRESENT, func(set uintptr, d *SP_DEVINFO_DATA) {
		id := devInstanceID(set, d)
		up := strings.ToUpper(id)
		if !strings.HasPrefix(up, "BTH") { // BTHENUM, BTHLE, BTHLEDEVICE, BTHHFENUM
			return
		}
		n := btNode{id: id, battery: -1}
		if typ, b, ok := devProp(set, d, &devpkeyBluetoothBattery); ok && typ == DEVPROP_TYPE_BYTE && len(b) >= 1 {
			n.battery = int(b[0])
		}
		if typ, b, ok := devProp(set, d, &devpkeyDeviceIsConnected); ok && typ == DEVPROP_TYPE_BOOLEAN && len(b) >= 1 {
			n.hasConn = true
			n.connected = b[0] != 0
		}
		if typ, b, ok := devProp(set, d, &devpkeyBluetoothClassOfDevice); ok && typ == DEVPROP_TYPE_UINT32 && len(b) >= 4 {
			n.cod = binary.LittleEndian.Uint32(b)
		}
		n.name = devPropString(set, d, &devpkeyFriendlyName)
		if n.name == "" {
			n.name = devPropString(set, d, &devpkeyDeviceDesc)
		}
		key := btAddrFromInstance(id)
		if key == "" {
			key = id
		}
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], n)
	})

	var out []Device
	needGatt := map[string]string{} // endereço -> nome
	for _, addr := range order {
		nodes := groups[addr]
		name, mainName, battery := "", "", -1
		hasConn, connected := false, false
		kind := ""
		for _, n := range nodes {
			if kind == "" && n.cod != 0 {
				kind = kindFromCoD(n.cod)
			}
			if kind == "" {
				kind = kindFromServices(n.id)
			}
			up := strings.ToUpper(n.id)
			isMain := strings.HasPrefix(up, `BTHENUM\DEV_`) || strings.HasPrefix(up, `BTHLE\DEV_`)
			if n.name != "" {
				if isMain && mainName == "" {
					mainName = n.name
				}
				// nós de serviço costumam ter nomes maiores ("... Hands-Free AG")
				if name == "" || len(n.name) < len(name) {
					name = n.name
				}
			}
			if n.battery >= 0 && n.battery > battery {
				battery = n.battery
			}
			if n.hasConn {
				hasConn = true
				connected = connected || n.connected
			}
		}
		if mainName != "" {
			name = mainName
		}
		if !hasConn {
			connected = true // sem informação: assume conectado
		}
		if battery < 0 {
			if connected && len(addr) == 12 {
				needGatt[addr] = name
			}
			continue
		}
		name = cleanBtName(name)
		if name == "" {
			name = "Dispositivo Bluetooth " + fmtAddr(addr)
		}
		if kind == "" {
			kind = kindFromName(name)
		}
		out = append(out, Device{
			Key: "bt:" + addr, Name: name, Kind: kind, Source: "Bluetooth",
			Level: battery, Connected: connected,
		})
	}

	// Plano B: ler a característica de bateria GATT (0x2A19) diretamente
	// de dispositivos BLE que expõem o Battery Service mas sem a propriedade acima.
	if len(needGatt) > 0 && pBluetoothGATTGetServices.Find() == nil {
		out = append(out, scanGattBattery(needGatt)...)
	}
	return out
}

var reBtSuffix = regexp.MustCompile(`(?i)\s+(hands-?free( ag)?( audio)?|stereo|avrcp transport)$`)

// remove sufixos de perfis ("Fone X Hands-Free AG" -> "Fone X")
func cleanBtName(s string) string {
	for i := 0; i < 3; i++ {
		s = strings.TrimSpace(reBtSuffix.ReplaceAllString(s, ""))
	}
	return s
}

func fmtAddr(a string) string {
	if len(a) != 12 {
		return a
	}
	return fmt.Sprintf("%s:%s:%s:%s:%s:%s", a[0:2], a[2:4], a[4:6], a[6:8], a[8:10], a[10:12])
}

// ---------- GATT Battery Service ----------

func interfacePaths(guid *GUID) []struct{ path, instance string } {
	var res []struct{ path, instance string }
	set, _, _ := pSetupDiGetClassDevsW.Call(uintptr(unsafe.Pointer(guid)), 0, 0, DIGCF_PRESENT|DIGCF_DEVICEINTERFACE)
	if set == INVALID_HANDLE_VALUE || set == 0 {
		return nil
	}
	defer pSetupDiDestroyList.Call(set)
	for i := uint32(0); ; i++ {
		var ifd SP_DEVICE_INTERFACE_DATA
		ifd.CbSize = uint32(unsafe.Sizeof(ifd))
		r, _, _ := pSetupDiEnumInterfaces.Call(set, 0, uintptr(unsafe.Pointer(guid)), uintptr(i), uintptr(unsafe.Pointer(&ifd)))
		if r == 0 {
			break
		}
		var req uint32
		pSetupDiGetIfaceDetailW.Call(set, uintptr(unsafe.Pointer(&ifd)), 0, 0, uintptr(unsafe.Pointer(&req)), 0)
		if req < 8 {
			continue
		}
		buf := make([]byte, req+4)
		if unsafe.Sizeof(uintptr(0)) == 8 {
			binary.LittleEndian.PutUint32(buf, 8)
		} else {
			binary.LittleEndian.PutUint32(buf, 6)
		}
		var did SP_DEVINFO_DATA
		did.CbSize = uint32(unsafe.Sizeof(did))
		r, _, _ = pSetupDiGetIfaceDetailW.Call(set, uintptr(unsafe.Pointer(&ifd)), uintptr(unsafe.Pointer(&buf[0])),
			uintptr(req), 0, uintptr(unsafe.Pointer(&did)))
		if r == 0 {
			continue
		}
		u := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[4])), (len(buf)-4)/2)
		res = append(res, struct{ path, instance string }{syscall.UTF16ToString(u), devInstanceID(set, &did)})
	}
	return res
}

func scanGattBattery(want map[string]string) []Device {
	var out []Device
	for _, it := range interfacePaths(&guidBatteryService) {
		addr := btAddrFromInstance(it.instance)
		name, ok := want[addr]
		if !ok {
			continue
		}
		lvl, err := readGattBattery(it.path)
		if err != nil {
			logf("GATT %s: %v", fmtAddr(addr), err)
			continue
		}
		if name == "" {
			name = "Dispositivo BLE " + fmtAddr(addr)
		}
		out = append(out, Device{Key: "bt:" + addr, Name: name, Kind: kindFromName(name), Source: "Bluetooth LE", Level: lvl, Connected: true})
	}
	return out
}

const (
	svcSize  = 24 // sizeof(BTH_LE_GATT_SERVICE)
	charSize = 36 // sizeof(BTH_LE_GATT_CHARACTERISTIC)
)

func readGattBattery(path string) (int, error) {
	h, err := syscall.CreateFile(u16(path), GENERIC_READ, FILE_SHARE_READ|FILE_SHARE_WRITE, nil, OPEN_EXISTING, 0, 0)
	if err != nil {
		return -1, err
	}
	defer syscall.CloseHandle(h)

	svcs := make([]byte, svcSize*8)
	var n uint16
	hr, _, _ := pBluetoothGATTGetServices.Call(uintptr(h), 8, uintptr(unsafe.Pointer(&svcs[0])), uintptr(unsafe.Pointer(&n)), 0)
	if hr != 0 || n == 0 {
		return -1, fmt.Errorf("GetServices hr=0x%x n=%d", uint32(hr), n)
	}
	var svc []byte
	for i := 0; i < int(n) && i < 8; i++ {
		s := svcs[i*svcSize : (i+1)*svcSize]
		if s[0] != 0 && binary.LittleEndian.Uint16(s[4:]) == 0x180F {
			svc = s
			break
		}
	}
	if svc == nil {
		return -1, fmt.Errorf("serviço 0x180F não encontrado")
	}
	chars := make([]byte, charSize*16)
	var cn uint16
	hr, _, _ = pBluetoothGATTGetChars.Call(uintptr(h), uintptr(unsafe.Pointer(&svc[0])), 16,
		uintptr(unsafe.Pointer(&chars[0])), uintptr(unsafe.Pointer(&cn)), 0)
	if hr != 0 {
		return -1, fmt.Errorf("GetCharacteristics hr=0x%x", uint32(hr))
	}
	for i := 0; i < int(cn) && i < 16; i++ {
		c := chars[i*charSize : (i+1)*charSize]
		if c[4] != 0 && binary.LittleEndian.Uint16(c[8:]) == 0x2A19 {
			for _, flags := range []uintptr{0x4 /*FORCE_READ_FROM_DEVICE*/, 0x8 /*FROM_CACHE*/} {
				val := make([]byte, 64)
				var req uint16
				hr, _, _ = pBluetoothGATTGetCharVal.Call(uintptr(h), uintptr(unsafe.Pointer(&c[0])), uintptr(len(val)),
					uintptr(unsafe.Pointer(&val[0])), uintptr(unsafe.Pointer(&req)), flags)
				if hr == 0 && binary.LittleEndian.Uint32(val) >= 1 {
					v := int(val[4])
					if v > 100 {
						v = 100
					}
					return v, nil
				}
			}
			return -1, fmt.Errorf("leitura do nível falhou hr=0x%x", uint32(hr))
		}
	}
	return -1, fmt.Errorf("característica 0x2A19 não encontrada")
}
