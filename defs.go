//go:build windows

package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ======================================================================
// "Receitas" de leitura de bateria (devices.json)
//
// Cada receita diz: qual dispositivo (VID/PID/interface), o que enviar
// (ou só escutar) e onde está a bateria na resposta. As receitas
// embutidas foram portadas de projetos open source (HeadsetControl,
// rivalcfg, hid-playstation do Linux). O diagnóstico grava receitas novas
// no mesmo formato em %APPDATA%\BateriaSemFio\devices.json.
// ======================================================================

//go:embed devices.json
var builtinDefsJSON []byte

// ---------- tipos JSON ----------

type U16 uint16

func (u *U16) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	v, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(s), "0x"), 16, 16)
	if err != nil {
		return fmt.Errorf("valor hex inválido %q", s)
	}
	*u = U16(v)
	return nil
}
func (u U16) MarshalJSON() ([]byte, error) { return []byte(fmt.Sprintf(`"0x%04X"`, uint16(u))), nil }

type HexBytes []byte

func parseHex(s string) ([]byte, []bool, error) {
	var b []byte
	var wild []bool
	for _, tok := range strings.Fields(strings.ReplaceAll(s, ",", " ")) {
		if tok == "??" || tok == "xx" || tok == "XX" {
			b, wild = append(b, 0), append(wild, true)
			continue
		}
		v, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(tok), "0x"), 16, 8)
		if err != nil {
			return nil, nil, fmt.Errorf("byte hex inválido %q", tok)
		}
		b, wild = append(b, byte(v)), append(wild, false)
	}
	return b, wild, nil
}

func (h *HexBytes) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, _, err := parseHex(s)
	*h = v
	return err
}
func (h HexBytes) MarshalJSON() ([]byte, error) { return json.Marshal(hexs(h)) }

// Pattern: prefixo esperado, "??" = qualquer byte
type Pattern struct {
	b    []byte
	wild []bool
}

func (p *Pattern) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	var err error
	p.b, p.wild, err = parseHex(s)
	return err
}
func (p Pattern) MarshalJSON() ([]byte, error) {
	parts := make([]string, len(p.b))
	for i, x := range p.b {
		if p.wild[i] {
			parts[i] = "??"
		} else {
			parts[i] = fmt.Sprintf("%02X", x)
		}
	}
	return json.Marshal(strings.Join(parts, " "))
}
func (p Pattern) Match(r []byte) bool {
	if len(r) < len(p.b) {
		return false
	}
	for i, x := range p.b {
		if !p.wild[i] && r[i] != x {
			return false
		}
	}
	return true
}

func matchAny(ps []Pattern, r []byte) bool {
	if len(ps) == 0 {
		return true
	}
	for _, p := range ps {
		if p.Match(r) {
			return true
		}
	}
	return false
}

// Field: como extrair um valor de uma resposta
type Field struct {
	Cmd       int     `json:"cmd,omitempty"`
	Byte      int     `json:"byte"`
	Len       int     `json:"len,omitempty"` // 1 (padrão) ou 2
	BigEndian bool    `json:"bigEndian,omitempty"`
	Mask      int     `json:"mask,omitempty"`
	Shift     int     `json:"shift,omitempty"`
	Min       *int    `json:"min,omitempty"` // escala linear min..max → 0..100
	Max       *int    `json:"max,omitempty"`
	Mul       float64 `json:"mul,omitempty"`
	Add       float64 `json:"add,omitempty"`
	Voltage   bool    `json:"voltage,omitempty"` // valor em mV → % (curva de lítio)
	Values    []int   `json:"values,omitempty"`  // charging/offline: valores que significam "sim" (vazio = diferente de 0)
	ValidMax  *int    `json:"validMax,omitempty"`
}

type Parser struct {
	Name            string    `json:"name,omitempty"`   // nome do modelo quando este formato casa
	Expect          []Pattern `json:"expect,omitempty"` // modo escuta: relatório precisa começar assim
	Battery         *Field    `json:"battery,omitempty"`
	Charging        *Field    `json:"charging,omitempty"`
	Offline         []Field   `json:"offline,omitempty"`
	ChargingAboveMv int       `json:"chargingAboveMv,omitempty"`
	// alguns aparelhos informam um nível sem sentido enquanto carregam
	IgnoreLevelWhileCharging bool `json:"ignoreLevelWhileCharging,omitempty"`
}

type Cmd struct {
	Send      HexBytes  `json:"send,omitempty"`
	Via       string    `json:"via,omitempty"` // output (padrão) | feature | getFeature | getInput
	ReportID  int       `json:"reportId,omitempty"`
	Expect    []Pattern `json:"expect,omitempty"`
	TimeoutMs int       `json:"timeoutMs,omitempty"`
	DelayMs   int       `json:"delayMs,omitempty"`
}

type Def struct {
	Name       string   `json:"name"`
	Kind       string   `json:"kind,omitempty"`
	Origin     string   `json:"origin,omitempty"`
	VID        U16      `json:"vid"`
	PIDs       []U16    `json:"pids,omitempty"`
	UsagePage  U16      `json:"usagePage,omitempty"`
	UsagePages []U16    `json:"usagePages,omitempty"` // alternativa: qualquer uma destas
	Usage      U16      `json:"usage,omitempty"`
	Interface  *int     `json:"interface,omitempty"`
	Mode       string   `json:"mode,omitempty"` // request (padrão) | listen
	Commands   []Cmd    `json:"commands,omitempty"`
	Parsers    []Parser `json:"parsers"`
	Approx     bool     `json:"approx,omitempty"`
	Estimate   *EstCfg  `json:"estimate,omitempty"` // modo "estimate"
	Note       string   `json:"note,omitempty"`
	user       bool
}

// EstCfg: aparelho cujo receptor não informa a bateria. O app estima a partir
// da última leitura real (Bluetooth) ou de "Carreguei", descontando o tempo de uso.
type EstCfg struct {
	HoursFull float64 `json:"hoursFull"` // duração de uma carga completa (fabricante)
	Link      string  `json:"link"`      // nome do mesmo aparelho no Bluetooth
}

func (d *Def) id() string { return fmt.Sprintf("%s|%04X", d.Name, uint16(d.VID)) }

type Reading struct {
	Name     string `json:"name,omitempty"`
	Level    int    `json:"level"`
	Charging bool   `json:"charging"`
	Offline  bool   `json:"offline"`
	Raw      string `json:"raw,omitempty"`
}

// ---------- carregar ----------

var (
	defsMu   sync.Mutex
	defsList []*Def
)

func userDefsPath() string {
	dir := filepath.Dir(logPath())
	return filepath.Join(dir, "devices.json")
}

func loadDefs() []*Def {
	defsMu.Lock()
	defer defsMu.Unlock()
	var out []*Def
	if b, err := os.ReadFile(userDefsPath()); err == nil {
		var u []*Def
		if err := json.Unmarshal(b, &u); err != nil {
			logf("devices.json do usuário inválido: %v", err)
		} else {
			for _, d := range u {
				d.user = true
			}
			out = append(out, u...)
		}
	}
	var builtin []*Def
	if err := json.Unmarshal(builtinDefsJSON, &builtin); err != nil {
		logf("ERRO nas receitas embutidas: %v", err)
	}
	out = append(out, builtin...)
	defsList = out
	return out
}

func saveUserDef(nd *Def) error {
	defsMu.Lock()
	defer defsMu.Unlock()
	var u []*Def
	if b, err := os.ReadFile(userDefsPath()); err == nil {
		json.Unmarshal(b, &u)
	}
	// substitui receita com mesmo nome+VID
	var keep []*Def
	for _, d := range u {
		if d.id() != nd.id() {
			keep = append(keep, d)
		}
	}
	keep = append([]*Def{nd}, keep...)
	b, _ := json.MarshalIndent(keep, "", "  ")
	return os.WriteFile(userDefsPath(), b, 0o644)
}

// ---------- extrair valores ----------

func (f *Field) raw(resps [][]byte) (int, error) {
	if f.Cmd < 0 || f.Cmd >= len(resps) || resps[f.Cmd] == nil {
		return 0, fmt.Errorf("sem resposta do comando %d", f.Cmd)
	}
	r := resps[f.Cmd]
	n := f.Len
	if n <= 0 {
		n = 1
	}
	if f.Byte < 0 || f.Byte+n > len(r) {
		return 0, fmt.Errorf("byte %d fora da resposta (%d bytes)", f.Byte, len(r))
	}
	v := int(r[f.Byte])
	if n == 2 {
		if f.BigEndian {
			v = int(r[f.Byte])<<8 | int(r[f.Byte+1])
		} else {
			v = int(r[f.Byte]) | int(r[f.Byte+1])<<8
		}
	}
	if f.Mask != 0 {
		v &= f.Mask
	}
	if f.Shift > 0 {
		v >>= f.Shift
	}
	return v, nil
}

func (f *Field) yes(resps [][]byte) bool {
	v, err := f.raw(resps)
	if err != nil {
		return false
	}
	if len(f.Values) == 0 {
		return v != 0
	}
	for _, x := range f.Values {
		if x == v {
			return true
		}
	}
	return false
}

func (f *Field) percent(v int) int {
	var p float64
	switch {
	case f.Voltage:
		return voltToPct(v)
	case f.Min != nil && f.Max != nil && *f.Max != *f.Min:
		p = float64(v-*f.Min) * 100 / float64(*f.Max-*f.Min)
	default:
		mul := f.Mul
		if mul == 0 {
			mul = 1
		}
		p = float64(v)*mul + f.Add
	}
	if p < 0 {
		p = 0
	}
	if p > 100 {
		p = 100
	}
	return int(p + 0.5)
}

func (p *Parser) apply(resps [][]byte) (Reading, error) {
	rd := Reading{Level: -1, Name: p.Name}
	for i := range p.Offline {
		if p.Offline[i].yes(resps) {
			rd.Offline = true
			return rd, nil
		}
	}
	if p.Charging != nil {
		rd.Charging = p.Charging.yes(resps)
	}
	if p.Battery == nil {
		return rd, errors.New("receita sem campo de bateria")
	}
	v, err := p.Battery.raw(resps)
	if err != nil {
		return rd, err
	}
	if p.Battery.ValidMax != nil && v > *p.Battery.ValidMax {
		return rd, fmt.Errorf("valor %d fora do esperado", v)
	}
	if p.IgnoreLevelWhileCharging && rd.Charging {
		return rd, nil
	}
	if p.ChargingAboveMv > 0 && v > p.ChargingAboveMv {
		rd.Charging = true
		return rd, nil
	}
	rd.Level = p.Battery.percent(v)
	return rd, nil
}

// ---------- escolher a coleção HID certa ----------

func (d *Def) matches(h hidInfo) bool {
	if h.VID != uint16(d.VID) {
		return false
	}
	if len(d.PIDs) > 0 {
		ok := false
		for _, p := range d.PIDs {
			if uint16(p) == h.PID {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if d.Interface != nil && h.Interface != *d.Interface {
		return false
	}
	if d.UsagePage != 0 && h.UsagePage != uint16(d.UsagePage) {
		return false
	}
	if len(d.UsagePages) > 0 {
		ok := false
		for _, u := range d.UsagePages {
			if uint16(u) == h.UsagePage {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	if d.Usage != 0 && h.Usage != uint16(d.Usage) {
		return false
	}
	if d.Mode == "estimate" { // só precisa saber se o receptor está no PC
		return true
	}
	if d.Mode == "listen" {
		return h.InLen > 0
	}
	if len(d.Commands) > 0 {
		switch d.Commands[0].Via {
		case "feature", "getFeature":
			return h.FeatLen > 0
		case "getInput":
			return h.InLen > 0
		default:
			return h.OutLen > 0
		}
	}
	return true
}

// ---------- modo requisição ----------

// No Windows, a resposta chega pela coleção que declara aquele relatório, que
// pode não ser a mesma em que o pedido foi escrito. Por isso escutamos todas
// as coleções de fabricante do mesmo aparelho.
func openReaders(writer hidInfo, group []hidInfo) []*hidDev {
	var out []*hidDev
	for _, g := range group {
		if g.Path == writer.Path || g.Key() != writer.Key() || g.InLen == 0 || !isVendorPage(g.UsagePage) {
			continue
		}
		d, err := openHidDev(g)
		if err != nil {
			continue
		}
		if !d.canRW {
			d.Close()
			continue
		}
		out = append(out, d)
	}
	return out
}

// waitReply lê de todas as coleções até um relatório casar com expect.
func waitReply(devs []*hidDev, expect []Pattern, timeout time.Duration) ([]byte, error) {
	ch := make(chan []byte, 32)
	done := make(chan struct{})
	var wg sync.WaitGroup
	deadline := time.Now().Add(timeout)
	for _, d := range devs {
		if !d.canRW {
			continue
		}
		wg.Add(1)
		go func(d *hidDev) {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
				}
				left := time.Until(deadline)
				if left <= 0 {
					return
				}
				if left > 200*time.Millisecond {
					left = 200 * time.Millisecond
				}
				raw, err := d.readRaw(left)
				if err == errTimeout {
					continue
				}
				if err != nil {
					return
				}
				select {
				case ch <- raw:
				case <-done:
					return
				}
			}
		}(d)
	}
	defer func() {
		close(done)
		wg.Wait()
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case raw := <-ch:
			r := stripID(raw)
			if matchAny(expect, r) {
				return r, nil
			}
		case <-timer.C:
			return nil, errTimeout
		}
	}
}

func runCommands(dev *hidDev, readers []*hidDev, cmds []Cmd) ([][]byte, error) {
	resps := make([][]byte, len(cmds))
	for i, c := range cmds {
		timeout := time.Duration(c.TimeoutMs) * time.Millisecond
		if timeout <= 0 {
			timeout = time.Second
		}
		var err error
		switch c.Via {
		case "feature":
			if err = dev.setFeature(c.Send); err == nil {
				time.Sleep(60 * time.Millisecond)
				id := byte(c.ReportID)
				if id == 0 && len(c.Send) > 0 {
					id = c.Send[0]
				}
				for try := 0; try < 4; try++ {
					resps[i], err = dev.getFeature(id)
					if err != nil || matchAny(c.Expect, resps[i]) {
						break
					}
					err = fmt.Errorf("resposta inesperada %s", hexs(resps[i]))
					time.Sleep(40 * time.Millisecond)
				}
			}
		case "getFeature":
			resps[i], err = dev.getFeature(byte(c.ReportID))
		case "getInput":
			resps[i], err = dev.getInputReport(byte(c.ReportID))
		default:
			all := append([]*hidDev{dev}, readers...)
			for _, d := range all {
				d.flush()
			}
			if err = dev.write(c.Send); err == nil {
				resps[i], err = waitReply(all, c.Expect, timeout)
			}
		}
		if err != nil {
			return resps, fmt.Errorf("comando %d (%s): %w", i, hexs(c.Send), err)
		}
		if c.DelayMs > 0 {
			time.Sleep(time.Duration(c.DelayMs) * time.Millisecond)
		}
	}
	return resps, nil
}

func (d *Def) runRequest(h hidInfo, group []hidInfo) (Reading, error) {
	dev, err := openHidDev(h)
	if err != nil {
		return Reading{}, err
	}
	defer dev.Close()
	readers := openReaders(h, group)
	defer func() {
		for _, r := range readers {
			r.Close()
		}
	}()
	resps, err := runCommands(dev, readers, d.Commands)
	var raws []string
	for _, r := range resps {
		raws = append(raws, hexs(r))
	}
	if err != nil {
		return Reading{Raw: strings.Join(raws, " | ")}, err
	}
	var lastErr error
	for i := range d.Parsers {
		rd, err := d.Parsers[i].apply(resps)
		rd.Raw = strings.Join(raws, " | ")
		if err == nil {
			return rd, nil
		}
		lastErr = err
	}
	return Reading{Raw: strings.Join(raws, " | ")}, lastErr
}

// ---------- modo escuta (dispositivos que mandam a bateria sozinhos) ----------

type listener struct {
	def  *Def
	info hidInfo
	mu   sync.Mutex
	last *Reading
	at   time.Time
	dead bool
	err  string
}

var (
	listenersMu sync.Mutex
	listeners   = map[string]*listener{}
)

func ensureListener(d *Def, h hidInfo) *listener {
	listenersMu.Lock()
	defer listenersMu.Unlock()
	key := d.id() + "|" + h.Path
	if l, ok := listeners[key]; ok && !l.dead {
		return l
	}
	l := &listener{def: d, info: h}
	if old, ok := listeners[key]; ok { // mantém a última leitura
		l.last, l.at = old.last, old.at
	}
	listeners[key] = l
	go l.run()
	return l
}

func (l *listener) run() {
	defer func() {
		if r := recover(); r != nil {
			logf("ERRO no ouvinte %s: %v", l.def.Name, r)
		}
		l.mu.Lock()
		l.dead = true
		l.mu.Unlock()
	}()
	dev, err := openHidDev(l.info)
	if err != nil {
		l.err = err.Error()
		return
	}
	defer dev.Close()
	if !dev.canRW {
		l.err = "coleção bloqueada pelo Windows"
		return
	}
	for {
		raw, err := dev.readRaw(2 * time.Second)
		if err == errTimeout {
			continue
		}
		if err != nil {
			l.err = err.Error()
			return
		}
		r := stripID(raw)
		for i := range l.def.Parsers {
			p := &l.def.Parsers[i]
			if !matchAny(p.Expect, r) {
				continue
			}
			rd, err := p.apply([][]byte{r})
			if err == nil {
				rd.Raw = hexs(r)
				l.mu.Lock()
				l.last, l.at = &rd, time.Now()
				l.mu.Unlock()
				break
			}
		}
	}
}

// ---------- varredura ----------

var (
	workingMu   sync.Mutex
	workingPath = map[string]string{} // receita → coleção que funcionou
)

func scanDefs(hids []hidInfo) []Device {
	var out []Device
	for _, d := range loadDefs() {
		if d.Mode == "estimate" { // tratado em applyEstimates
			continue
		}
		var cands []hidInfo
		for _, h := range hids {
			if d.matches(h) {
				cands = append(cands, h)
			}
		}
		if len(cands) == 0 {
			continue
		}
		key := cands[0].Key()
		noteHandled(key, "Receita: "+d.Name)
		dev := Device{Key: "def:" + d.id(), Name: d.Name, Kind: d.Kind, Source: "Receita", Level: -1, Connected: true, Approx: d.Approx}
		if d.Kind == "" {
			dev.Kind = kindFromName(d.Name)
		}

		if d.Mode == "listen" {
			var best *Reading
			var bestAt time.Time
			for _, h := range cands {
				l := ensureListener(d, h)
				l.mu.Lock()
				if l.last != nil && l.at.After(bestAt) {
					best, bestAt = l.last, l.at
				}
				l.mu.Unlock()
			}
			if best != nil && time.Since(bestAt) < 30*time.Minute {
				dev.Level, dev.Charging, dev.Connected = best.Level, best.Charging, !best.Offline
				if best.Name != "" {
					dev.Name = best.Name
				}
				noteResult(key, fmt.Sprintf("%s: %d%% (escuta, %s)", d.Name, best.Level, best.Raw))
			} else {
				noteResult(key, d.Name+": aguardando o dispositivo enviar dados")
			}
			out = append(out, dev)
			continue
		}

		// coloca a coleção que funcionou da última vez na frente
		workingMu.Lock()
		wp := workingPath[d.id()]
		workingMu.Unlock()
		for i, h := range cands {
			if h.Path == wp && i > 0 {
				cands[0], cands[i] = cands[i], cands[0]
			}
		}
		var lastErr error
		ok := false
		for _, h := range cands {
			rd, err := d.runRequest(h, hids)
			if err != nil {
				lastErr = err
				logf("receita %s em %s: %v [%s]", d.Name, h.Path, err, rd.Raw)
				continue
			}
			workingMu.Lock()
			workingPath[d.id()] = h.Path
			workingMu.Unlock()
			dev.Level, dev.Charging, dev.Connected = rd.Level, rd.Charging, !rd.Offline
			if rd.Name != "" {
				dev.Name = rd.Name
			}
			noteResult(key, fmt.Sprintf("%s: nível %d, carregando=%v, desligado=%v [%s]", d.Name, rd.Level, rd.Charging, rd.Offline, rd.Raw))
			ok = true
			break
		}
		if !ok {
			// receptor conectado mas sem resposta → periférico desligado/fora de alcance
			dev.Connected = false
			noteResult(key, fmt.Sprintf("%s: sem resposta (%v)", d.Name, lastErr))
		}
		out = append(out, dev)
	}
	return out
}

// ---------- notas para o diagnóstico ----------

var (
	notesMu     sync.Mutex
	handledBy   = map[string][]string{}
	resultNotes = map[string][]string{}
)

func resetNotes() {
	notesMu.Lock()
	handledBy = map[string][]string{}
	resultNotes = map[string][]string{}
	notesMu.Unlock()
}

func noteHandled(key, by string) {
	notesMu.Lock()
	defer notesMu.Unlock()
	for _, x := range handledBy[key] {
		if x == by {
			return
		}
	}
	handledBy[key] = append(handledBy[key], by)
}

func noteResult(key, text string) {
	notesMu.Lock()
	resultNotes[key] = append(resultNotes[key], text)
	notesMu.Unlock()
}

func (d *Def) matchesPage(p uint16) bool {
	for _, u := range d.UsagePages {
		if uint16(u) == p {
			return true
		}
	}
	return false
}
