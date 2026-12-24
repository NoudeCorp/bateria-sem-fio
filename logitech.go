//go:build windows

package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Suporte a periféricos Logitech (receptores Unifying, Lightspeed e Bolt,
// além de dispositivos ligados direto por cabo/Bluetooth) usando o
// protocolo HID++ 2.0 — o mesmo que o G HUB / Options+ usam.

const (
	logiVID = 0x046D
	swID    = 0x0A // identifica nossas requisições (evita confundir com G HUB)
)

type hidppError byte

func (e hidppError) Error() string { return fmt.Sprintf("erro HID++ 0x%02x", byte(e)) }

// request envia uma requisição HID++ 2.0 longa e espera a resposta.
func (d *hidDev) request(devIdx, feat, fn byte, timeout time.Duration, params ...byte) ([]byte, error) {
	d.flush()
	w := d.wbuf[:20]
	for i := range w {
		w[i] = 0
	}
	fnsw := fn<<4 | swID
	w[0], w[1], w[2], w[3] = 0x11, devIdx, feat, fnsw
	copy(w[4:], params)
	if _, err := d.io(pWriteFile, &d.ovW, d.evW, w, 1000); err != nil {
		return nil, fmt.Errorf("escrita: %w", err)
	}
	deadline := time.Now().Add(timeout)
	for {
		left := time.Until(deadline)
		if left <= 0 {
			return nil, errTimeout
		}
		buf := d.rbuf[:d.inLen]
		n, err := d.io(pReadFile, &d.ovR, d.evR, buf, uint32(left/time.Millisecond)+1)
		if err != nil {
			return nil, err
		}
		if n < 7 || buf[1] != devIdx {
			continue
		}
		switch {
		case buf[0] == 0x11 && buf[2] == 0xFF && buf[3] == feat && buf[4] == fnsw:
			return nil, hidppError(buf[5])
		case buf[0] == 0x10 && buf[2] == 0x8F && buf[3] == feat:
			return nil, hidppError(buf[5]) // erro HID++ 1.0 (ex.: dispositivo desligado)
		case buf[0] == 0x11 && buf[2] == feat && buf[3] == fnsw:
			res := make([]byte, 16)
			copy(res, buf[4:n])
			return res, nil
		}
	}
}

func (d *hidDev) featureIndex(devIdx byte, featureID uint16) (byte, error) {
	r, err := d.request(devIdx, 0x00, 0x0, 600*time.Millisecond, byte(featureID>>8), byte(featureID))
	if err != nil {
		return 0, err
	}
	if r[0] == 0 {
		return 0, errors.New("recurso não suportado")
	}
	return r[0], nil
}

var logiKinds = map[byte]string{
	0: "Teclado", 1: "Controle", 2: "Teclado numérico", 3: "Mouse", 4: "Touchpad",
	5: "Trackball", 6: "Apresentador", 8: "Headset", 12: "Gamepad",
}

// curva aproximada tensão (mV) -> % para baterias de lítio
var voltCurve = [][2]int{
	{4186, 100}, {4067, 90}, {3989, 80}, {3922, 70}, {3859, 60}, {3811, 50},
	{3778, 40}, {3751, 30}, {3717, 20}, {3671, 10}, {3646, 5}, {3579, 2}, {3500, 0},
}

func voltToPct(mv int) int {
	if mv >= voltCurve[0][0] {
		return 100
	}
	for i := 1; i < len(voltCurve); i++ {
		hi, lo := voltCurve[i-1], voltCurve[i]
		if mv >= lo[0] {
			return lo[1] + (mv-lo[0])*(hi[1]-lo[1])/(hi[0]-lo[0])
		}
	}
	return 0
}

func (d *hidDev) battery(devIdx byte) (level int, charging bool, err error) {
	// 0x1004 Unified Battery (dispositivos recentes)
	if fi, e := d.featureIndex(devIdx, 0x1004); e == nil {
		if r, e := d.request(devIdx, fi, 1, time.Second); e == nil {
			level = int(r[0])
			if level == 0 && r[1] != 0 { // só reporta faixas
				switch {
				case r[1]&0x08 != 0:
					level = 90
				case r[1]&0x04 != 0:
					level = 60
				case r[1]&0x02 != 0:
					level = 20
				default:
					level = 5
				}
			}
			return level, r[2] == 1 || r[2] == 2, nil
		}
	}
	// 0x1000 Battery Level Status
	if fi, e := d.featureIndex(devIdx, 0x1000); e == nil {
		if r, e := d.request(devIdx, fi, 0, time.Second); e == nil {
			return int(r[0]), r[2] == 1 || r[2] == 2 || r[2] == 4, nil
		}
	}
	// 0x1001 Battery Voltage (ex.: G305, G703, G903)
	if fi, e := d.featureIndex(devIdx, 0x1001); e == nil {
		if r, e := d.request(devIdx, fi, 0, time.Second); e == nil {
			mv := int(r[0])<<8 | int(r[1])
			return voltToPct(mv), r[2]&0x80 != 0, nil
		}
	}
	// 0x1F20 ADC Measurement (headsets G533/G933/G935/G Pro X)
	if fi, e := d.featureIndex(devIdx, 0x1F20); e == nil {
		if r, e := d.request(devIdx, fi, 0, time.Second); e == nil {
			mv := int(r[0])<<8 | int(r[1])
			if mv > 0 {
				return voltToPct(mv), r[2] == 3, nil
			}
		}
	}
	return -1, false, errors.New("nenhum recurso de bateria")
}

func (d *hidDev) deviceName(devIdx byte) (name string, kind string) {
	fi, err := d.featureIndex(devIdx, 0x0005)
	if err != nil {
		return "", ""
	}
	if r, err := d.request(devIdx, fi, 0, time.Second); err == nil {
		total := int(r[0])
		var sb []byte
		for len(sb) < total && len(sb) < 64 {
			c, err := d.request(devIdx, fi, 1, time.Second, byte(len(sb)))
			if err != nil {
				break
			}
			before := len(sb)
			for _, ch := range c {
				if ch == 0 || len(sb) >= total {
					break
				}
				sb = append(sb, ch)
			}
			if len(sb) == before {
				break
			}
		}
		name = strings.TrimSpace(string(sb))
	}
	if r, err := d.request(devIdx, fi, 2, time.Second); err == nil {
		kind = logiKinds[r[0]]
	}
	return
}

func scanLogitech(hids []hidInfo) []Device {
	var out []Device
	seen := map[string]bool{}
	for _, info := range hids {
		if info.VID != logiVID || info.OutLen != 20 {
			continue
		}
		long := (info.UsagePage == 0xFF00 && info.Usage == 0x0002) || (info.UsagePage == 0xFF43 && info.Usage == 0x0202)
		if !long {
			continue
		}
		d, err := openHidDev(info)
		if err != nil {
			logf("Logitech: não abriu %s (%s): %v", info.Product, info.Path, err)
			continue
		}
		if !d.canRW {
			d.Close()
			continue
		}
		noteHandled(info.Key(), "Logitech HID++")
		receiver := strings.Contains(strings.ToLower(info.Product), "receiver")
		var indices []byte
		if receiver {
			indices = []byte{1, 2, 3, 4, 5, 6}
		} else {
			indices = []byte{0xFF}
		}
		found := false
		try := func(idx byte) {
			r, err := d.request(idx, 0x00, 0x1, 400*time.Millisecond, 0, 0, 0x5A)
			if err != nil || r[0] < 2 {
				return
			}
			found = true
			name, kind := d.deviceName(idx)
			if name == "" {
				name = fmt.Sprintf("Logitech %04X #%d", info.PID, idx)
			}
			lvl, chg, err := d.battery(idx)
			if err != nil {
				logf("Logitech %s: %v", name, err)
				return
			}
			if kind == "" {
				kind = kindFromName(name)
			}
			key := "lg:" + normName(name)
			if seen[key] {
				return
			}
			seen[key] = true
			out = append(out, Device{Key: key, Name: name, Kind: kind, Source: "Logitech",
				Level: lvl, Charging: chg, Connected: true})
		}
		for _, idx := range indices {
			try(idx)
		}
		if !found && !receiver { // receptor com nome diferente
			for idx := byte(1); idx <= 6; idx++ {
				try(idx)
			}
		}
		d.Close()
	}
	return out
}
