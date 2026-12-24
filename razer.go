//go:build windows

package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Razer: protocolo de 90 bytes via feature report (documentado pelo
// projeto OpenRazer). Comando 0x07/0x80 = nível da bateria (0-255),
// 0x07/0x84 = carregando. Funciona com qualquer periférico Razer sem fio,
// sem precisar de lista de modelos: os com fio respondem "não suportado".

const razerVID = 0x1532

var razerTransactionIDs = []byte{0x1F, 0x3F, 0xFF, 0x08}

func razerReport(tid, class, id, size byte) []byte {
	r := make([]byte, 91) // [0] = Report ID 0
	r[2] = tid
	r[6] = size
	r[7] = class
	r[8] = id
	var crc byte
	for i := 3; i < 89; i++ { // bytes 2..87 do relatório de 90
		crc ^= r[i]
	}
	r[89] = crc
	return r
}

func (d *hidDev) razerQuery(tid, class, id byte) ([]byte, error) {
	if err := d.setFeature(razerReport(tid, class, id, 0x02)); err != nil {
		return nil, err
	}
	for try := 0; try < 4; try++ {
		time.Sleep(time.Duration(40+try*40) * time.Millisecond)
		resp, err := d.getFeature(0)
		if err != nil {
			return nil, err
		}
		if len(resp) < 11 {
			return nil, errors.New("resposta curta")
		}
		switch resp[1] {
		case 0x02: // sucesso
			if resp[7] == class && resp[8] == id {
				return resp, nil
			}
		case 0x01: // ocupado, tenta de novo
			continue
		case 0x05:
			return nil, errors.New("não suportado")
		case 0x03:
			return nil, errors.New("falha")
		case 0x04:
			return nil, errTimeout
		}
	}
	return nil, errTimeout
}

func scanRazer(hids []hidInfo) []Device {
	byPID := map[uint16][]hidInfo{}
	var order []uint16
	for _, h := range hids {
		if h.VID != razerVID || h.FeatLen != 91 {
			continue
		}
		if _, ok := byPID[h.PID]; !ok {
			order = append(order, h.PID)
		}
		byPID[h.PID] = append(byPID[h.PID], h)
	}
	var out []Device
	for _, pid := range order {
		cands := byPID[pid]
		key := cands[0].Key()
		noteHandled(key, "Razer")
		done := false
		for _, h := range cands {
			dev, err := openHidDev(h)
			if err != nil {
				continue
			}
			for _, tid := range razerTransactionIDs {
				resp, err := dev.razerQuery(tid, 0x07, 0x80)
				if err != nil {
					if err.Error() == "não suportado" {
						noteResult(key, "Razer: dispositivo não informa bateria (provavelmente com fio)")
						done = true
						break
					}
					continue
				}
				raw := int(resp[10])
				charging := false
				if c, err := dev.razerQuery(tid, 0x07, 0x84); err == nil {
					charging = c[10] != 0
				}
				name := strings.TrimSpace(h.Product)
				if name == "" {
					name = fmt.Sprintf("Razer %04X", pid)
				}
				d := Device{Key: "razer:" + key, Name: name, Kind: kindFromName(name), Source: "Razer",
					Level: raw * 100 / 255, Charging: charging, Connected: raw > 0 || charging}
				noteResult(key, fmt.Sprintf("Razer: bateria %d/255 (transação 0x%02X) [%s]", raw, tid, hexs(resp[:16])))
				out = append(out, d)
				done = true
				break
			}
			dev.Close()
			if done {
				break
			}
		}
		if !done {
			noteResult(key, "Razer: sem resposta ao comando de bateria")
		}
	}
	return out
}
