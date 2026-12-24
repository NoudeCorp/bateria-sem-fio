package main

import (
	"testing"
	"time"
)

func TestEstimateDrainPauseAndLearn(t *testing.T) {
	cfg := EstConfig{ID: "x", Name: "Fuxi-H3", HoursFull: 20}
	var s EstState
	t0 := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	r := 80
	s.Tick(cfg, t0, &r, true, time.Hour)
	if s.Rounded() != 80 {
		t.Fatalf("leitura real: %d", s.Rounded())
	}
	// 2 h ligado no receptor: 20 h = 100% → -10 pontos
	for i := 1; i <= 120; i++ {
		s.Tick(cfg, t0.Add(time.Duration(i)*time.Minute), nil, true, 3*time.Minute)
	}
	if s.Rounded() != 70 {
		t.Fatalf("depois de 2 h: %d", s.Rounded())
	}
	// pausado (present=false): não desconta
	for i := 121; i <= 240; i++ {
		s.Tick(cfg, t0.Add(time.Duration(i)*time.Minute), nil, false, 3*time.Minute)
	}
	if s.Rounded() != 70 {
		t.Fatalf("pausado: %d", s.Rounded())
	}
	// leitura real mais baixa que a estimada → aprende que a bateria dura menos
	r = 60
	s.Tick(cfg, t0.Add(241*time.Minute), &r, true, 3*time.Minute)
	if s.Learned != 1 || s.HoursFull >= 20 {
		t.Fatalf("aprendizado: %d ajustes, %.1f h", s.Learned, s.HoursFull)
	}
	s.MarkCharged(t0.Add(5 * time.Hour))
	if s.Rounded() != 100 {
		t.Fatal("carreguei")
	}
}
