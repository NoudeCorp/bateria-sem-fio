//go:build windows

package main

import (
	"sort"
	"strings"
	"sync"
)

// Device representa um periférico sem fio com bateria.
type Device struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`   // "Mouse", "Teclado", "Headset"...
	Source    string `json:"source"` // por onde a bateria foi lida
	Level     int    `json:"level"`  // 0-100, -1 = desconhecido
	Charging  bool   `json:"charging"`
	Connected bool   `json:"connected"`
	Paused    bool   `json:"paused,omitempty"` // estimativa pausada manualmente
	Approx    bool   `json:"approx"`           // aparelho só informa faixas (ex.: 0-4), ou estimativa
}

func (d Device) Label() string {
	n := d.Name
	if d.Kind != "" && !strings.Contains(strings.ToLower(n), strings.ToLower(d.Kind)) {
		n = d.Kind + " " + n
	}
	return n
}

func normName(s string) string {
	s = strings.ToLower(s)
	for _, w := range []string{"logitech", "wireless", "gaming", "mouse", "headset", "keyboard", "lightspeed", "receiver", "dongle", "(", ")"} {
		s = strings.ReplaceAll(s, w, "")
	}
	return strings.NewReplacer(" ", "", "-", "", "_", "", "/", "").Replace(s)
}

func sameDevice(a, b string) bool {
	na, nb := normName(a), normName(b)
	if na == "" || nb == "" {
		return false
	}
	if len(na) >= 4 && len(nb) >= 4 && (strings.Contains(na, nb) || strings.Contains(nb, na)) {
		return true
	}
	return na == nb
}

var (
	lastHidsMu sync.Mutex
	lastHids   []hidInfo
)

// scanAll coleta dispositivos de todas as fontes e remove duplicados.
// A ordem define a prioridade quando o mesmo aparelho aparece em mais de uma.
func scanAll() []Device {
	resetNotes()
	hids := hidEnumerate()
	lastHidsMu.Lock()
	lastHids = hids
	lastHidsMu.Unlock()

	var all []Device
	run := func(name string, f func() []Device) {
		defer func() {
			if r := recover(); r != nil {
				logf("ERRO na fonte %s: %v", name, r)
			}
		}()
		devs := f()
		logf("fonte %s: %d dispositivo(s)", name, len(devs))
		all = append(all, devs...)
	}
	run("Logitech HID++", func() []Device { return scanLogitech(hids) })
	run("Razer", func() []Device { return scanRazer(hids) })
	run("Receitas", func() []Device { return scanDefs(hids) })
	run("HID padrão", func() []Device { return scanStdHID(hids) })
	run("G HUB", scanGHub)
	run("XInput", scanXInput)
	run("Bluetooth", scanBluetooth)
	all = applyEstimates(all, hids)

	var out []Device
	for _, d := range all {
		dup := false
		for i, o := range out {
			if !sameDevice(d.Name, o.Name) {
				continue
			}
			dup = true
			// um registro conectado com nível vence um desconectado/sem nível
			if (!o.Connected || o.Level < 0) && d.Connected && d.Level >= 0 {
				out[i] = d
			}
			break
		}
		if !dup {
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := rank(out[i]), rank(out[j])
		if ri != rj {
			return ri < rj
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func rank(d Device) int {
	switch {
	case d.Connected && d.Level >= 0:
		return 0
	case d.Connected:
		return 1
	default:
		return 2
	}
}
