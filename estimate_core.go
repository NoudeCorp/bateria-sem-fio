package main

// Estimativa de bateria para aparelhos cujo receptor não informa a bateria
// (ex.: Havit Fuxi-H3 no 2.4 GHz). Ideia:
//   - quando o aparelho está no Bluetooth, a leitura real é guardada;
//   - no receptor, conta como ligado enquanto o receptor está no PC, exceto
//     quando o usuário marca "Desliguei o fone" no menu (alguns receptores
//     continuam aparecendo com o aparelho desligado), e desconta a bateria
//     pelo tempo de uso;
//   - comparando duas leituras reais, aprende quanto a bateria dura de fato.

import (
	"math"
	"time"
)

type EstConfig struct {
	ID        string  // identificador estável
	Name      string  // nome exibido
	Kind      string  // Headset, Mouse...
	Link      string  // nome do mesmo aparelho no Bluetooth (fonte da leitura real)
	HoursFull float64 // duração de uma carga completa (informada pelo fabricante)
}

type EstState struct {
	Level           float64   `json:"level"`
	Known           bool      `json:"known"`
	HoursFull       float64   `json:"hoursFull"` // aprendido; começa com o do fabricante
	LastRealLevel   int       `json:"lastRealLevel"`
	LastRealAt      time.Time `json:"lastRealAt"`
	OnSecsSinceReal float64   `json:"onSecsSinceReal"` // tempo ligado no receptor desde a última leitura real
	LastTick        time.Time `json:"lastTick"`
	Learned         int       `json:"learned"` // quantas vezes a duração foi recalculada
	Paused          bool      `json:"paused"`  // "Desliguei o fone" marcado no menu
}

// Tick avança a estimativa. real != nil quando há leitura real (Bluetooth);
// present = receptor conectado (aparelho ligado). maxGap limita o tempo
// contado entre duas atualizações (PC suspenso, app fechado...).
func (s *EstState) Tick(cfg EstConfig, now time.Time, real *int, present bool, maxGap time.Duration) {
	if s.HoursFull <= 0 {
		s.HoursFull = cfg.HoursFull
	}
	if s.HoursFull <= 0 {
		s.HoursFull = 20
	}
	dt := time.Duration(0)
	if !s.LastTick.IsZero() {
		dt = now.Sub(s.LastTick)
		if dt < 0 {
			dt = 0
		}
		if dt > maxGap {
			dt = maxGap
		}
	}
	s.LastTick = now

	if real != nil {
		r := *real
		// aprende a duração: queda real entre duas leituras x tempo ligado no receptor
		if !s.LastRealAt.IsZero() && s.OnSecsSinceReal >= 3600 && s.LastRealLevel-r >= 8 {
			measured := (s.OnSecsSinceReal / 3600) * 100 / float64(s.LastRealLevel-r)
			measured = math.Max(5, math.Min(100, measured))
			s.HoursFull = 0.6*s.HoursFull + 0.4*measured
			s.Learned++
		}
		s.Level, s.Known = float64(r), true
		s.LastRealLevel, s.LastRealAt, s.OnSecsSinceReal = r, now, 0
		return
	}
	if present && s.Known {
		s.Level -= dt.Hours() * 100 / s.HoursFull
		if s.Level < 0 {
			s.Level = 0
		}
		s.OnSecsSinceReal += dt.Seconds()
	}
}

// MarkCharged: o usuário avisou que carregou (100%).
func (s *EstState) MarkCharged(now time.Time) {
	s.Level, s.Known = 100, true
	s.LastRealLevel, s.LastRealAt, s.OnSecsSinceReal = 100, now, 0
	s.LastTick = now
}

func (s *EstState) Rounded() int { return int(math.Round(s.Level)) }
