//go:build windows

package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

// Marcas reconhecidas: mesmo quando não há receita de leitura, o
// diagnóstico identifica a marca e mostra orientações específicas
// (ex.: marca só com fio, ou que precisa do modo "aprender").

//go:embed brands.json
var brandsJSON []byte

type Brand struct {
	Name   string   `json:"name"`
	VIDs   []U16    `json:"vids,omitempty"`
	Match  []string `json:"match,omitempty"` // palavras no nome do produto/fabricante
	Wired  bool     `json:"wired,omitempty"` // só produtos com fio (sem bateria)
	Models []string `json:"models,omitempty"`
	IDs    []string `json:"ids,omitempty"` // "VID:PID" exatos (ex.: "040B:0897")
	Note   string   `json:"note"`
}

var (
	brandsOnce sync.Once
	brandsList []Brand
)

func brands() []Brand {
	brandsOnce.Do(func() {
		if err := json.Unmarshal(brandsJSON, &brandsList); err != nil {
			logf("ERRO em brands.json: %v", err)
		}
	})
	return brandsList
}

func brandForID(vid, pid uint16, product, manufacturer string) *Brand {
	text := strings.ToLower(product + " " + manufacturer)
	id := fmt.Sprintf("%04X:%04X", vid, pid)
	for i := range brands() {
		b := &brandsList[i]
		for _, x := range b.IDs {
			if strings.EqualFold(x, id) {
				return b
			}
		}
		for _, v := range b.VIDs {
			if uint16(v) == vid {
				return b
			}
		}
		for _, w := range b.Match {
			if strings.Contains(text, strings.ToLower(w)) {
				return b
			}
		}
	}
	return nil
}
