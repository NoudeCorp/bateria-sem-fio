//go:build windows

package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ======================================================================
// Diagnóstico guiado: uma página local (só acessível neste PC, com token)
// que ajuda a identificar o periférico, testa todos os métodos, grava o
// que o receptor envia e sugere/salva uma receita de leitura.
// ======================================================================

//go:embed ui.html
var uiHTML []byte

var (
	diagOnce  sync.Once
	diagURL   string
	diagToken string
)

func openDiag() {
	diagOnce.Do(func() {
		b := make([]byte, 16)
		rand.Read(b)
		diagToken = hex.EncodeToString(b)
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			logf("diagnóstico: não abriu porta: %v", err)
			return
		}
		diagURL = fmt.Sprintf("http://%s/?t=%s", ln.Addr().String(), diagToken)
		mux := http.NewServeMux()
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("t") != diagToken {
				http.Error(w, "acesso negado", 403)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(uiHTML)
		})
		api := func(path string, h func(r *http.Request) (any, error)) {
			mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Token") != diagToken && r.URL.Query().Get("t") != diagToken {
					http.Error(w, "acesso negado", 403)
					return
				}
				defer func() {
					if e := recover(); e != nil {
						logf("ERRO api %s: %v", path, e)
						http.Error(w, fmt.Sprint(e), 500)
					}
				}()
				v, err := h(r)
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				if err != nil {
					w.WriteHeader(400)
					json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
					return
				}
				if path == "/api/report" {
					w.Header().Set("Content-Disposition", `attachment; filename="bateria-sem-fio-relatorio.json"`)
				}
				enc := json.NewEncoder(w)
				enc.SetIndent("", " ")
				enc.Encode(v)
			})
		}
		api("/api/state", apiState)
		api("/api/snapshot", apiSnapshot)
		api("/api/probe", apiProbe)
		api("/api/capture/start", apiCaptureStart)
		api("/api/capture/stop", apiCaptureStop)
		api("/api/capture/mark", apiCaptureMark)
		api("/api/capture", apiCapture)
		api("/api/test", apiTest)
		api("/api/learn", apiLearn)
		api("/api/rescan", func(*http.Request) (any, error) { startScan(); return "ok", nil })
		api("/api/openfolder", func(*http.Request) (any, error) { shellOpen(filepath.Dir(userDefsPath())); return "ok", nil })
		api("/api/report", apiReport)
		go http.Serve(ln, mux)
		logf("diagnóstico em %s", ln.Addr())
	})
	if diagURL != "" {
		shellOpen(diagURL)
	}
}

// ---------- estado / lista de dispositivos ----------

type physDev struct {
	Key          string    `json:"key"`
	VID          string    `json:"vid"`
	PID          string    `json:"pid"`
	Product      string    `json:"product"`
	Manufacturer string    `json:"manufacturer"`
	Collections  []hidInfo `json:"collections"`
	HandledBy    []string  `json:"handledBy"`
	Results      []string  `json:"results"`
	Vendor       bool      `json:"vendorPages"` // tem páginas de fabricante (0xFF00+)
	Audio        bool      `json:"audio"`       // parece ser fone (controles de áudio/telefonia)
	Score        int       `json:"score"`       // probabilidade de ser receptor sem fio
	Brand        *Brand    `json:"brand,omitempty"`
}

func groupHids(hids []hidInfo) []*physDev {
	notesMu.Lock()
	defer notesMu.Unlock()
	m := map[string]*physDev{}
	var order []string
	for _, h := range hids {
		k := h.Key()
		p, ok := m[k]
		if !ok {
			p = &physDev{Key: k, VID: fmt.Sprintf("%04X", h.VID), PID: fmt.Sprintf("%04X", h.PID),
				HandledBy: handledBy[k], Results: resultNotes[k]}
			m[k] = p
			order = append(order, k)
		}
		if p.Product == "" {
			p.Product = h.Product
		}
		if p.Manufacturer == "" {
			p.Manufacturer = h.Manufacturer
		}
		if isVendorPage(h.UsagePage) {
			p.Vendor = true
		}
		if h.UsagePage == 0x0B || h.UsagePage == 0x0C {
			p.Audio = true
		}
		p.Collections = append(p.Collections, h)
	}
	var out []*physDev
	for _, k := range order {
		p := m[k]
		l := strings.ToLower(p.Product + " " + p.Manufacturer)
		for _, w := range []string{"receiver", "dongle", "wireless", "2.4", "usb audio", "headset", "gaming", "receptor"} {
			if strings.Contains(l, w) {
				p.Score += 2
			}
		}
		if p.Vendor {
			p.Score += 2
		}
		if p.Audio {
			p.Score++
		}
		if strings.Contains(l, "microsoft") && p.VID == "045E" && !strings.Contains(l, "xbox") {
			p.Score -= 2
		}
		if len(p.Collections) > 0 {
			if b := brandForID(p.Collections[0].VID, p.Collections[0].PID, p.Product, p.Manufacturer); b != nil {
				p.Brand = b
				if b.Wired {
					p.Score -= 3
				} else {
					p.Score += 3
				}
			}
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

func apiState(*http.Request) (any, error) {
	devMu.Lock()
	devs := append([]Device(nil), devices...)
	ls := lastScan
	devMu.Unlock()
	lastHidsMu.Lock()
	hids := append([]hidInfo(nil), lastHids...)
	lastHidsMu.Unlock()
	var userDefs []*Def
	for _, d := range loadDefs() {
		if d.user {
			userDefs = append(userDefs, d)
		}
	}
	return map[string]any{
		"brands":   brands(),
		"devices":  devs,
		"lastScan": ls.Format("15:04:05"),
		"scanning": scanning.Load(),
		"hid":      groupHids(hids),
		"userDefs": userDefs,
		"defsPath": userDefsPath(),
	}, nil
}

func apiSnapshot(*http.Request) (any, error) {
	seen := map[string]string{}
	for _, h := range hidEnumerate() {
		if _, ok := seen[h.Key()]; !ok || seen[h.Key()] == "" {
			seen[h.Key()] = h.Product
		}
	}
	return seen, nil
}

func hidsFor(key string) []hidInfo {
	var out []hidInfo
	for _, h := range hidEnumerate() {
		if h.Key() == key {
			out = append(out, h)
		}
	}
	return out
}

// ---------- testes automáticos ----------

type attempt struct {
	Method     string   `json:"method"`
	Collection string   `json:"collection"`
	Sent       string   `json:"sent,omitempty"`
	Response   string   `json:"response,omitempty"`
	Result     string   `json:"result"`
	OK         bool     `json:"ok"`
	Suggest    *Def     `json:"suggest,omitempty"`
	Reading    *Reading `json:"reading,omitempty"`
}

func colDesc(h hidInfo) string {
	return fmt.Sprintf("interface %d · col %d · página %04X/%04X · in %d out %d feat %d",
		h.Interface, h.Collection, h.UsagePage, h.Usage, h.InLen, h.OutLen, h.FeatLen)
}

func cloneDefFor(d *Def, h hidInfo, name string) *Def {
	b, _ := json.Marshal(d)
	var nd Def
	json.Unmarshal(b, &nd)
	nd.Name = name
	nd.VID = U16(h.VID)
	nd.PIDs = []U16{U16(h.PID)}
	iface := h.Interface
	nd.Interface = &iface
	nd.UsagePage, nd.Usage = U16(h.UsagePage), U16(h.Usage)
	nd.UsagePages = nil
	nd.Origin = "diagnóstico (baseado em " + d.Name + ")"
	return &nd
}

func plausible(rd Reading) bool { return !rd.Offline && rd.Level > 0 && rd.Level <= 100 }

func apiProbe(r *http.Request) (any, error) {
	key := r.URL.Query().Get("key")
	active := r.URL.Query().Get("active") == "1"
	hids := hidsFor(key)
	if len(hids) == 0 {
		return nil, fmt.Errorf("dispositivo %s não encontrado (está conectado?)", key)
	}
	name := hids[0].Product
	if name == "" {
		name = "Dispositivo " + key
	}
	var res []attempt
	add := func(a attempt) { res = append(res, a) }

	// 1) padrão HID
	for _, h := range hids {
		if h.InputValCaps == 0 && h.FeatValCaps == 0 {
			continue
		}
		sr := readStdBattery(h, 1500*time.Millisecond)
		if len(sr.Found) == 0 {
			continue
		}
		a := attempt{Method: "Bateria HID padrão", Collection: colDesc(h), Result: strings.Join(append(sr.Found, sr.Details...), "; ")}
		if sr.Level >= 0 {
			a.OK, a.Reading = true, &Reading{Level: sr.Level}
		}
		add(a)
	}

	// 2) leitura de feature/input reports declarados (somente leitura, seguro)
	for _, h := range hids {
		dev, err := openHidDev(h)
		if err != nil {
			add(attempt{Method: "Abrir coleção", Collection: colDesc(h), Result: err.Error()})
			continue
		}
		ids := map[byte]bool{}
		if pp, ok := dev.preparsed(); ok {
			for _, c := range valueCaps(pp, HidP_Feature, h.FeatValCaps) {
				ids[c.ReportID] = true
			}
			pHidD_FreePreparsedData.Call(pp)
		}
		if h.FeatLen > 0 && len(ids) == 0 {
			ids[0] = true
		}
		for id := range ids {
			b, err := dev.getFeature(id)
			a := attempt{Method: fmt.Sprintf("Ler feature report %d", id), Collection: colDesc(h)}
			if err != nil {
				a.Result = err.Error()
			} else {
				a.Response, a.Result = hexs(b), "lido"
			}
			add(a)
		}
		dev.Close()
	}

	// 3) escuta passiva rápida
	listenResults := quickListen(hids, 3*time.Second)
	for _, a := range listenResults {
		add(a)
	}

	// 4) protocolos conhecidos (ativo: envia consultas)
	if active {
		for _, d := range loadDefs() {
			if d.Mode == "listen" || len(d.Commands) == 0 {
				continue
			}
			for _, h := range hids {
				// mesma "família": mesma página de fabricante e tamanho de relatório compatível
				if d.UsagePage != 0 && uint16(d.UsagePage) != h.UsagePage {
					continue
				}
				if d.UsagePage == 0 && !isVendorPage(h.UsagePage) {
					continue
				}
				if len(d.UsagePages) > 0 && !d.matchesPage(h.UsagePage) {
					continue
				}
				if h.OutLen == 0 && (d.Commands[0].Via == "" || d.Commands[0].Via == "output") {
					continue
				}
				test := cloneDefFor(d, h, name)
				for i := range test.Commands {
					if test.Commands[i].TimeoutMs == 0 {
						test.Commands[i].TimeoutMs = 400
					}
				}
				rd, err := test.runRequest(h, hids)
				a := attempt{Method: "Protocolo " + d.Name, Collection: colDesc(h), Sent: cmdsHex(d.Commands), Response: rd.Raw}
				if err != nil {
					a.Result = err.Error()
				} else {
					a.Result = fmt.Sprintf("nível %d%%, carregando=%v, desligado=%v", rd.Level, rd.Charging, rd.Offline)
					a.Reading = &rd
					if plausible(rd) {
						a.OK, a.Suggest = true, test
					}
				}
				add(a)
			}
		}
		// HID++ (Logitech e clones)
		for _, h := range hids {
			if h.OutLen != 20 || (h.UsagePage != 0xFF00 && h.UsagePage != 0xFF43) {
				continue
			}
			dev, err := openHidDev(h)
			if err != nil || !dev.canRW {
				continue
			}
			for _, idx := range []byte{0xFF, 1, 2} {
				r, err := dev.request(idx, 0x00, 0x1, 400*time.Millisecond, 0, 0, 0x5A)
				a := attempt{Method: fmt.Sprintf("HID++ índice %02X", idx), Collection: colDesc(h)}
				if err != nil {
					a.Result = err.Error()
				} else {
					a.Response = hexs(r)
					lvl, chg, err := dev.battery(idx)
					if err == nil {
						a.OK, a.Result, a.Reading = true, fmt.Sprintf("HID++ %d.%d · bateria %d%%", r[0], r[1], lvl), &Reading{Level: lvl, Charging: chg}
					} else {
						a.Result = fmt.Sprintf("HID++ %d.%d respondeu, mas: %v", r[0], r[1], err)
					}
				}
				add(a)
			}
			dev.Close()
		}
		// Razer
		for _, h := range hids {
			if h.FeatLen != 91 {
				continue
			}
			dev, err := openHidDev(h)
			if err != nil {
				continue
			}
			for _, tid := range razerTransactionIDs {
				resp, err := dev.razerQuery(tid, 0x07, 0x80)
				a := attempt{Method: fmt.Sprintf("Protocolo Razer (transação %02X)", tid), Collection: colDesc(h)}
				if err != nil {
					a.Result = err.Error()
					add(a)
					continue
				}
				a.Response, a.OK = hexs(resp[:16]), true
				a.Result = fmt.Sprintf("bateria %d%%", int(resp[10])*100/255)
				a.Reading = &Reading{Level: int(resp[10]) * 100 / 255}
				add(a)
				break
			}
			dev.Close()
		}
	}
	out := map[string]any{"key": key, "name": name, "collections": hids, "attempts": res}
	if b := brandForID(hids[0].VID, hids[0].PID, hids[0].Product, hids[0].Manufacturer); b != nil {
		out["brand"] = b
	}
	// guardado para ir junto no relatório
	probeMu.Lock()
	lastProbe = out
	probeMu.Unlock()
	return out, nil
}

var (
	probeMu   sync.Mutex
	lastProbe map[string]any
)

func cmdsHex(cs []Cmd) string {
	var p []string
	for _, c := range cs {
		v := c.Via
		if v == "" {
			v = "output"
		}
		p = append(p, v+": "+hexs(c.Send))
	}
	return strings.Join(p, " → ")
}

func quickListen(hids []hidInfo, dur time.Duration) []attempt {
	var mu sync.Mutex
	var wg sync.WaitGroup
	var out []attempt
	for _, h := range hids {
		if h.InLen == 0 {
			continue
		}
		wg.Add(1)
		go func(h hidInfo) {
			defer wg.Done()
			dev, err := openHidDev(h)
			if err != nil {
				return
			}
			defer dev.Close()
			a := attempt{Method: "Escutar 3 s", Collection: colDesc(h)}
			if !dev.canRW {
				a.Result = "bloqueada pelo Windows (mouse/teclado) — normal"
				mu.Lock()
				out = append(out, a)
				mu.Unlock()
				return
			}
			seen := map[string]int{}
			var order []string
			deadline := time.Now().Add(dur)
			for time.Now().Before(deadline) {
				raw, err := dev.readRaw(time.Until(deadline))
				if err != nil {
					break
				}
				s := hexs(stripID(raw))
				if seen[s] == 0 {
					order = append(order, s)
				}
				seen[s]++
			}
			if len(order) == 0 {
				a.Result = "nada recebido (normal se o aparelho só envia quando algo muda)"
			} else {
				a.Result = fmt.Sprintf("%d relatório(s) diferentes", len(order))
				if len(order) > 6 {
					order = order[:6]
				}
				a.Response = strings.Join(order, "\n")
			}
			mu.Lock()
			out = append(out, a)
			mu.Unlock()
		}(h)
	}
	wg.Wait()
	return out
}

// ---------- gravação (captura) ----------

type capRecord struct {
	T     int64  `json:"t"` // ms desde o início
	Col   int    `json:"col"`
	Src   string `json:"src"` // "in" ou "feat"
	Hex   string `json:"hex"`
	Count int    `json:"count"`
	LastT int64  `json:"lastT"`
	data  []byte
}

type capMark struct {
	T       int64  `json:"t"`
	Label   string `json:"label"`
	Percent int    `json:"percent,omitempty"`
}

type captureSession struct {
	mu      sync.Mutex
	Key     string       `json:"key"`
	Name    string       `json:"name"`
	Start   time.Time    `json:"start"`
	Cols    []hidInfo    `json:"collections"`
	Records []*capRecord `json:"records"`
	Marks   []capMark    `json:"marks"`
	Errors  []string     `json:"errors"`
	stop    chan struct{}
	running bool
	last    map[string]*capRecord
}

var (
	capMu  sync.Mutex
	curCap *captureSession
)

func (s *captureSession) add(col int, src string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := time.Since(s.Start).Milliseconds()
	k := fmt.Sprintf("%d|%s", col, src)
	h := hexs(data)
	if l := s.last[k]; l != nil && l.Hex == h {
		l.Count++
		l.LastT = t
		return
	}
	if len(s.Records) >= 20000 {
		return
	}
	r := &capRecord{T: t, Col: col, Src: src, Hex: h, Count: 1, LastT: t, data: append([]byte(nil), data...)}
	s.Records = append(s.Records, r)
	s.last[k] = r
}

func apiCaptureStart(r *http.Request) (any, error) {
	key := r.URL.Query().Get("key")
	hids := hidsFor(key)
	if len(hids) == 0 {
		return nil, fmt.Errorf("dispositivo %s não encontrado", key)
	}
	capMu.Lock()
	if curCap != nil && curCap.running {
		close(curCap.stop)
		curCap.running = false
	}
	s := &captureSession{Key: key, Name: hids[0].Product, Start: time.Now(), Cols: hids, stop: make(chan struct{}), running: true, last: map[string]*capRecord{}}
	curCap = s
	capMu.Unlock()

	for i, h := range hids {
		i, h := i, h
		if h.InLen > 0 {
			go s.listenLoop(i, h)
		}
		if h.FeatLen > 0 { // consulta feature reports a cada 3 s
			go func() {
				dev, err := openHidDev(h)
				if err != nil {
					return
				}
				defer dev.Close()
				ids := map[byte]bool{}
				if pp, ok := dev.preparsed(); ok {
					for _, c := range valueCaps(pp, HidP_Feature, h.FeatValCaps) {
						ids[c.ReportID] = true
					}
					pHidD_FreePreparsedData.Call(pp)
				}
				if len(ids) == 0 {
					ids[0] = true
				}
				tk := time.NewTicker(3 * time.Second)
				defer tk.Stop()
				for {
					for id := range ids {
						if b, err := dev.getFeature(id); err == nil {
							s.add(i, fmt.Sprintf("feat%d", id), b)
						}
					}
					select {
					case <-s.stop:
						return
					case <-tk.C:
					}
				}
			}()
		}
	}
	return map[string]any{"ok": true, "collections": len(hids)}, nil
}

// listenLoop lê os relatórios de entrada de uma coleção. Se o receptor
// some e volta (alguns fazem isso ao ligar/desligar o aparelho), reabre a
// mesma coleção — achando-a de novo pela interface, coleção e página de uso.
func (s *captureSession) listenLoop(i int, h hidInfo) {
	defer func() {
		if r := recover(); r != nil {
			logf("ERRO na captura: %v", r)
		}
	}()
	errf := func(format string, a ...any) {
		s.mu.Lock()
		if len(s.Errors) < 200 {
			s.Errors = append(s.Errors, fmt.Sprintf("col %d: ", i)+fmt.Sprintf(format, a...))
		}
		s.mu.Unlock()
	}
	reconnected := false
	for {
		select {
		case <-s.stop:
			return
		default:
		}
		dev, err := openHidDev(h)
		if err == nil && dev.canRW && reconnected {
			reconnected = false
			errf("receptor reconectado, continuando a gravação")
		}
		if err != nil || !dev.canRW {
			if dev != nil {
				dev.Close()
			}
			// procura a coleção de novo (o caminho pode mudar ao reconectar)
			time.Sleep(time.Second)
			for _, n := range hidEnumerate() {
				if n.VID == h.VID && n.PID == h.PID && n.Interface == h.Interface && n.Collection == h.Collection && n.UsagePage == h.UsagePage {
					h = n
					break
				}
			}
			continue
		}
		for {
			select {
			case <-s.stop:
				dev.Close()
				return
			default:
			}
			raw, err := dev.readRaw(500 * time.Millisecond)
			if err == errTimeout {
				continue
			}
			if err != nil {
				errf("receptor desconectou (%v)", err)
				reconnected = true
				break
			}
			s.add(i, "in", stripID(raw))
		}
		dev.Close()
		time.Sleep(500 * time.Millisecond)
	}
}

func apiCaptureStop(*http.Request) (any, error) {
	capMu.Lock()
	defer capMu.Unlock()
	if curCap != nil && curCap.running {
		close(curCap.stop)
		curCap.running = false
	}
	return "ok", nil
}

func apiCaptureMark(r *http.Request) (any, error) {
	var m capMark
	json.NewDecoder(r.Body).Decode(&m)
	capMu.Lock()
	s := curCap
	capMu.Unlock()
	if s == nil {
		return nil, fmt.Errorf("nenhuma gravação em andamento")
	}
	s.mu.Lock()
	m.T = time.Since(s.Start).Milliseconds()
	s.Marks = append(s.Marks, m)
	s.mu.Unlock()
	return "ok", nil
}

func apiCapture(*http.Request) (any, error) {
	capMu.Lock()
	s := curCap
	capMu.Unlock()
	if s == nil {
		return map[string]any{"running": false}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	groups, cands := analyze(s)
	recent := s.Records
	if len(recent) > 40 {
		recent = recent[len(recent)-40:]
	}
	return map[string]any{
		"running": s.running, "key": s.Key, "name": s.Name,
		"elapsed": time.Since(s.Start).Milliseconds(), "marks": s.Marks,
		"total": len(s.Records), "recent": recent, "groups": groups,
		"candidates": cands, "errors": s.Errors, "collections": s.Cols,
	}, nil
}

// ---------- análise: onde está a bateria? ----------

type capGroup struct {
	ID      string `json:"id"`
	Col     int    `json:"col"`
	Src     string `json:"src"`
	Prefix  string `json:"prefix"`
	Len     int    `json:"len"`
	Count   int    `json:"count"`
	Last    string `json:"last"`
	Changed []int  `json:"changed"` // offsets que já mudaram
	records []*capRecord
}

type candidate struct {
	Group   string `json:"group"`
	Offset  int    `json:"offset"`
	Type    string `json:"type"` // pct | bars | mv | charging
	Values  []int  `json:"values"`
	Current int    `json:"current"`
	Score   int    `json:"score"`
	Why     string `json:"why"`
	Def     *Def   `json:"def,omitempty"`
}

func analyze(s *captureSession) ([]*capGroup, []candidate) {
	gm := map[string]*capGroup{}
	var order []string
	for _, r := range s.Records {
		if len(r.data) == 0 {
			continue
		}
		id := fmt.Sprintf("c%d-%s-%02X-%d", r.Col, r.Src, r.data[0], len(r.data))
		g, ok := gm[id]
		if !ok {
			g = &capGroup{ID: id, Col: r.Col, Src: r.Src, Prefix: fmt.Sprintf("%02X", r.data[0]), Len: len(r.data)}
			gm[id] = g
			order = append(order, id)
		}
		g.Count += r.Count
		g.records = append(g.records, r)
		g.Last = r.Hex
	}
	// porcentagem informada pelo usuário (última)
	userPct := -1
	var chargeOn, chargeOff int64 = -1, -1
	var powerMarks []int64
	for _, m := range s.Marks {
		if m.Percent > 0 {
			userPct = m.Percent
		}
		switch m.Label {
		case "charge_on":
			chargeOn = m.T
		case "charge_off":
			chargeOff = m.T
		case "power":
			powerMarks = append(powerMarks, m.T)
		}
	}

	var groups []*capGroup
	var cands []candidate
	for _, id := range order {
		g := gm[id]
		groups = append(groups, g)
		if g.Len < 2 {
			continue
		}
		col := s.Cols[g.Col]
		for off := 1; off < g.Len; off++ {
			var vals []int
			seen := map[int]bool{}
			var series []struct {
				t int64
				v int
			}
			for _, r := range g.records {
				v := int(r.data[off])
				series = append(series, struct {
					t int64
					v int
				}{r.T, v})
				if !seen[v] {
					seen[v] = true
					vals = append(vals, v)
				}
			}
			if len(vals) > 1 {
				g.Changed = append(g.Changed, off)
			}
			cur := series[len(series)-1].v
			mk := func(typ string, score int, why string, f Field, ch *Field) {
				d := learnedDef(s, col, g, f, ch)
				cands = append(cands, candidate{Group: g.ID, Offset: off, Type: typ, Values: firstN(vals, 12), Current: cur, Score: score, Why: why, Def: d})
			}
			if len(vals) > 12 { // muda demais: é sensor/contador, não bateria
				continue
			}
			// bandeira de carregamento: muda logo depois de conectar/desconectar o cabo
			if chargeOn >= 0 && len(vals) > 1 && len(vals) <= 3 { // bandeiras têm poucos valores
				before, after := -1, -1
				for _, p := range series {
					if p.t < chargeOn {
						before = p.v
					} else if after < 0 && p.t < chargeOn+15000 {
						after = p.v
					}
				}
				if before >= 0 && after >= 0 && before != after {
					score := 6
					why := fmt.Sprintf("mudou de %d para %d logo depois de você conectar o carregador", before, after)
					if chargeOff > chargeOn {
						for _, p := range series {
							if p.t > chargeOff && p.t < chargeOff+15000 && p.v == before {
								score += 3
								why += " e voltou ao normal quando desconectou"
								break
							}
						}
					}
					mk("charging", score, why, Field{}, &Field{Byte: off, Values: []int{after}})
				}
			}
			if off+1 < g.Len { // 16 bits em mV
				for _, be := range []bool{true, false} {
					okMv := true
					var v16 int
					for _, r := range g.records {
						if be {
							v16 = int(r.data[off])<<8 | int(r.data[off+1])
						} else {
							v16 = int(r.data[off]) | int(r.data[off+1])<<8
						}
						if v16 < 3300 || v16 > 4400 {
							okMv = false
							break
						}
					}
					if okMv {
						why := fmt.Sprintf("%d mV parece tensão de bateria de lítio (≈%d%%)", v16, voltToPct(v16))
						mk("mv", 5, why, Field{Byte: off, Len: 2, BigEndian: be, Voltage: true}, nil)
					}
				}
			}
			allIn := func(lo, hi int) bool {
				for _, v := range vals {
					if v < lo || v > hi {
						return false
					}
				}
				return true
			}
			if allIn(1, 100) && !(len(vals) == 1 && (cur == 1 || cur == 100)) {
				score, why := 1, fmt.Sprintf("valor %d entre 1 e 100", cur)
				if userPct > 0 {
					diff := cur - userPct
					if diff < 0 {
						diff = -diff
					}
					if diff <= 7 {
						score += 6
						why += fmt.Sprintf(", bate com os %d%% que você informou", userPct)
					} else if diff > 25 {
						score -= 2
					}
				}
				if len(vals) > 1 && decreasing(series) {
					score += 2
					why += ", e foi diminuindo com o tempo"
				}
				if afterPower(series, powerMarks) {
					score++
					why += ", enviado quando o aparelho ligou"
				}
				mk("pct", score, why, Field{Byte: off, ValidMax: intp(100)}, nil)
			}
			for _, max := range []int{3, 4, 5, 8, 10} {
				if allIn(0, max) && cur > 0 && max >= 4 && (len(vals) > 1 || userPct > 0) {
					p := cur * 100 / max
					score, why := 0, fmt.Sprintf("valor %d pode ser nível %d de %d (≈%d%%)", cur, cur, max, p)
					if userPct > 0 {
						diff := p - userPct
						if diff < 0 {
							diff = -diff
						}
						if diff <= 15 {
							score += 4
							why += fmt.Sprintf(", perto dos %d%% informados", userPct)
						}
					}
					if score > 0 {
						mk("bars", score, why, Field{Byte: off, Min: intp(0), Max: intp(max)}, nil)
					}
					break
				}
			}
		}
	}
	// junta a melhor bandeira de carregamento à receita de bateria do mesmo grupo
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].Score > cands[j].Score })
	for i := range cands {
		if cands[i].Type == "charging" {
			continue
		}
		for _, c := range cands {
			if c.Type == "charging" && c.Group == cands[i].Group && cands[i].Def != nil {
				ch := c.Def.Parsers[0].Charging
				cands[i].Def.Parsers[0].Charging = ch
				cands[i].Score++
				break
			}
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].Score > cands[j].Score })
	if len(cands) > 20 {
		cands = cands[:20]
	}
	return groups, cands
}

func learnedDef(s *captureSession, col hidInfo, g *capGroup, bat Field, ch *Field) *Def {
	name := s.Name
	if name == "" {
		name = "Dispositivo " + s.Key
	}
	iface := col.Interface
	d := &Def{Name: name, Kind: kindFromHID(col), Origin: "aprendido no diagnóstico",
		VID: U16(col.VID), PIDs: []U16{U16(col.PID)}, UsagePage: U16(col.UsagePage), Usage: U16(col.Usage), Interface: &iface}
	p := Parser{}
	if bat.Byte > 0 || bat.Voltage || bat.Max != nil {
		b := bat
		p.Battery = &b
	}
	if ch != nil {
		c := *ch
		p.Charging = &c
	}
	if strings.HasPrefix(g.Src, "feat") {
		var id int
		fmt.Sscanf(g.Src, "feat%d", &id)
		d.Commands = []Cmd{{Via: "getFeature", ReportID: id}}
	} else {
		d.Mode = "listen"
		var pt Pattern
		json.Unmarshal([]byte(`"`+g.Prefix+`"`), &pt)
		p.Expect = []Pattern{pt}
	}
	if bat.Max != nil && *bat.Max <= 10 {
		d.Approx = true
	}
	d.Parsers = []Parser{p}
	return d
}

func decreasing(series []struct {
	t int64
	v int
}) bool {
	for i := 1; i < len(series); i++ {
		if series[i].v > series[i-1].v {
			return false
		}
	}
	return true
}

func afterPower(series []struct {
	t int64
	v int
}, marks []int64) bool {
	for _, m := range marks {
		for _, p := range series {
			if p.t >= m && p.t < m+10000 {
				return true
			}
		}
	}
	return false
}

func firstN(v []int, n int) []int {
	if len(v) > n {
		return v[:n]
	}
	return v
}

func intp(v int) *int { return &v }

// ---------- testar / salvar receita ----------

func apiTest(r *http.Request) (any, error) {
	var d Def
	if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
		return nil, fmt.Errorf("receita inválida: %v", err)
	}
	var cands []hidInfo
	allHids := hidEnumerate()
	for _, h := range allHids {
		if d.matches(h) {
			cands = append(cands, h)
		}
	}
	if len(cands) == 0 {
		return nil, fmt.Errorf("nenhuma coleção do dispositivo corresponde à receita (está conectado?)")
	}
	if d.Mode == "listen" {
		var res []map[string]any
		deadline := time.Now().Add(4 * time.Second)
		for _, h := range cands {
			dev, err := openHidDev(h)
			if err != nil || !dev.canRW {
				continue
			}
			for time.Now().Before(deadline) {
				raw, err := dev.readRaw(time.Until(deadline))
				if err != nil {
					break
				}
				rr := stripID(raw)
				for i := range d.Parsers {
					if matchAny(d.Parsers[i].Expect, rr) {
						rd, err := d.Parsers[i].apply([][]byte{rr})
						rd.Raw = hexs(rr)
						if err == nil {
							dev.Close()
							return map[string]any{"ok": true, "reading": rd}, nil
						}
						res = append(res, map[string]any{"error": err.Error(), "raw": rd.Raw})
					}
				}
			}
			dev.Close()
		}
		return map[string]any{"ok": false, "error": "nenhum relatório correspondente em 4 s (talvez o aparelho só envie quando algo muda)", "details": res}, nil
	}
	var errs []string
	for _, h := range cands {
		rd, err := d.runRequest(h, allHids)
		if err == nil {
			return map[string]any{"ok": true, "reading": rd}, nil
		}
		errs = append(errs, err.Error()+" ["+rd.Raw+"]")
	}
	return map[string]any{"ok": false, "error": strings.Join(errs, "; ")}, nil
}

func apiLearn(r *http.Request) (any, error) {
	var d Def
	if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
		return nil, fmt.Errorf("receita inválida: %v", err)
	}
	if d.Name == "" || len(d.Parsers) == 0 {
		return nil, fmt.Errorf("receita incompleta")
	}
	for _, p := range d.Parsers {
		if p.Battery == nil && p.Charging == nil {
			return nil, fmt.Errorf("receita sem campo de bateria")
		}
	}
	if err := saveUserDef(&d); err != nil {
		return nil, err
	}
	logf("receita salva: %s", d.Name)
	startScan()
	return map[string]any{"ok": true, "path": userDefsPath()}, nil
}

func apiReport(r *http.Request) (any, error) {
	st, _ := apiState(r)
	c, _ := apiCapture(r)
	capMu.Lock()
	var recs []capRecord
	if curCap != nil {
		curCap.mu.Lock()
		for _, r := range curCap.Records {
			recs = append(recs, *r)
		}
		curCap.mu.Unlock()
	}
	capMu.Unlock()
	probeMu.Lock()
	probe := lastProbe
	probeMu.Unlock()
	return map[string]any{
		"app": "Bateria Sem Fio", "generated": time.Now().Format(time.RFC3339),
		"state": st, "capture": c, "allRecords": recs, "probe": probe,
	}, nil
}
