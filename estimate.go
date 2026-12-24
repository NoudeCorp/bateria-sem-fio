//go:build windows

package main

// Estimativa para aparelhos cujo receptor não informa a bateria (ver
// estimate_core.go). As receitas com "mode": "estimate" dizem qual receptor
// observar e qual aparelho Bluetooth dá a leitura real.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var (
	estMu      sync.Mutex
	estLoaded  bool
	estStates  = map[string]*EstState{}
	estCfgs    []EstConfig
	estPresent = map[string]bool{}
)

func estPath() string { return filepath.Join(filepath.Dir(logPath()), "estimates.json") }

func estLoad() {
	if estLoaded {
		return
	}
	estLoaded = true
	if b, err := os.ReadFile(estPath()); err == nil {
		if err := json.Unmarshal(b, &estStates); err != nil || estStates == nil {
			estStates = map[string]*EstState{}
		}
	}
}

func estSave() {
	b, _ := json.MarshalIndent(estStates, "", "  ")
	os.WriteFile(estPath(), b, 0o644)
}

// applyEstimates acrescenta à lista os aparelhos estimados cujo receptor está
// no PC e que não têm leitura real agora. Quando há leitura real (Bluetooth),
// ela é usada para recalibrar a estimativa.
func applyEstimates(devs []Device, hids []hidInfo) []Device {
	estMu.Lock()
	defer estMu.Unlock()
	estLoad()

	var cfgs []EstConfig
	var defs []*Def
	for _, d := range loadDefs() {
		if d.Mode != "estimate" || d.Estimate == nil {
			continue
		}
		kind := d.Kind
		if kind == "" {
			kind = kindFromName(d.Name)
		}
		link := d.Estimate.Link
		if link == "" {
			link = d.Name
		}
		cfgs = append(cfgs, EstConfig{ID: d.id(), Name: d.Name, Kind: kind, Link: link, HoursFull: d.Estimate.HoursFull})
		defs = append(defs, d)
	}
	estCfgs = cfgs

	now := time.Now()
	gap := time.Duration(settings.IntervalSec*3) * time.Second
	if gap <= 0 {
		gap = 3 * time.Minute
	}
	for i, cfg := range cfgs {
		d := defs[i]
		present := false
		for _, h := range hids {
			if d.matches(h) {
				present = true
				noteHandled(hidKeyFor(h), "Estimativa: "+d.Name)
				break
			}
		}
		var real *int
		for _, dv := range devs {
			if dv.Source != "Estimativa" && dv.Connected && dv.Level >= 0 && sameDevice(dv.Name, cfg.Link) {
				lv := dv.Level
				real = &lv
				break
			}
		}
		st := estStates[cfg.ID]
		if st == nil {
			st = &EstState{}
			estStates[cfg.ID] = st
		}

		prev, known := estPresent[cfg.ID]
		if !known || prev != present {
			if present {
				logf("estimativa %s: receptor conectado", cfg.Name)
			} else {
				logf("estimativa %s: receptor ausente (pausado)", cfg.Name)
			}
			estPresent[cfg.ID] = present
		}
		// Pausa manual ("Desliguei o fone"): sai sozinha quando o receptor é
		// recolocado ou quando chega uma leitura real pelo Bluetooth.
		if st.Paused && ((known && !prev && present) || real != nil) {
			st.Paused = false
			logf("estimativa %s: pausa encerrada automaticamente", cfg.Name)
		}
		st.Tick(cfg, now, real, present && !st.Paused, gap)

		if real == nil && present {
			dev := Device{Key: "est:" + cfg.ID, Name: cfg.Name, Kind: cfg.Kind, Source: "Estimativa",
				Level: -1, Connected: true, Approx: true, Paused: st.Paused}
			if st.Known {
				dev.Level = st.Rounded()
			}
			paused := ""
			if st.Paused {
				paused = " [pausado]"
			}
			logf("estimativa %s: %.1f%% (duração %.1f h, %d ajuste(s))%s", cfg.Name, st.Level, st.HoursFull, st.Learned, paused)
			devs = append(devs, dev)
		}
	}
	if len(cfgs) > 0 {
		estSave()
	}
	return devs
}

func hidKeyFor(h hidInfo) string { return fmt.Sprintf("%04X:%04X", h.VID, h.PID) }

// estMarkCharged: menu "Carreguei o X (marcar 100%)".
func estMarkCharged(i int) {
	estMu.Lock()
	defer estMu.Unlock()
	estLoad()
	if i < 0 || i >= len(estCfgs) {
		return
	}
	st := estStates[estCfgs[i].ID]
	if st == nil {
		st = &EstState{}
		estStates[estCfgs[i].ID] = st
	}
	st.MarkCharged(time.Now())
	estSave()
	logf("estimativa %s: marcado como carregado (100%%)", estCfgs[i].Name)
}

// estTogglePaused: menu "Desliguei o X (pausar estimativa)".
func estTogglePaused(i int) {
	estMu.Lock()
	defer estMu.Unlock()
	estLoad()
	if i < 0 || i >= len(estCfgs) {
		return
	}
	cfg := estCfgs[i]
	st := estStates[cfg.ID]
	if st == nil {
		st = &EstState{}
		estStates[cfg.ID] = st
	}
	// fecha a contagem até agora antes de mudar o estado
	st.Tick(cfg, time.Now(), nil, !st.Paused && estPresent[cfg.ID], time.Duration(settings.IntervalSec*3)*time.Second)
	st.Paused = !st.Paused
	estSave()
	logf("estimativa %s: pausa manual = %v", cfg.Name, st.Paused)
}

func estIsPaused(id string) bool {
	estMu.Lock()
	defer estMu.Unlock()
	st := estStates[id]
	return st != nil && st.Paused
}

func estConfigs() []EstConfig {
	estMu.Lock()
	defer estMu.Unlock()
	return append([]EstConfig(nil), estCfgs...)
}
