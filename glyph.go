package main

// Renderizador vetorial dos ícones (sem dependência do Windows, para poder
// ser testado em qualquer sistema). Os desenhos são os ícones de contorno
// do Lucide (lucide.dev, licença ISC): mouse, keyboard, headphones,
// gamepad-2, battery e zap — no mesmo estilo das imagens de referência.
// Os números usam a fonte Inter (SIL OFL), pré-renderizada em fontdata.bin
// por tools/gen_font.py.

import (
	_ "embed"
	"math"
	"strconv"
	"strings"
	"sync"
)

type seg struct{ ax, ay, bx, by float64 }

// Desenhos em coordenadas 24x24, traço de 2 unidades, pontas arredondadas.
var glyphSVG = map[string][]string{
	"mouse": {
		"rect 5 2 14 20 7",
		"M12 6v4",
	},
	"keyboard": {
		"rect 2 4 20 16 2",
		"M6 8h.01", "M10 8h.01", "M14 8h.01", "M18 8h.01",
		"M8 12h.01", "M12 12h.01", "M16 12h.01",
		"M7 16h10",
	},
	"headset": {
		"M3 14h3a2 2 0 0 1 2 2v3a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-7a9 9 0 0 1 18 0v7a2 2 0 0 1-2 2h-1a2 2 0 0 1-2-2v-3a2 2 0 0 1 2-2h3",
	},
	"gamepad": {
		"M6 11h4", "M8 9v4", "M15 12h.01", "M18 10h.01",
		"M17.32 5H6.68a4 4 0 0 0-3.978 3.59c-.006.052-.01.101-.017.152C2.604 9.416 2 14.456 2 16a3 3 0 0 0 3 3c1 0 1.5-.5 2-1l1.414-1.414A2 2 0 0 1 9.828 16h4.344a2 2 0 0 1 1.414.586L17 18c.5.5 1 1 2 1a3 3 0 0 0 3-3c0-1.545-.604-6.584-.685-7.258-.007-.05-.011-.1-.017-.151A4 4 0 0 0 17.32 5z",
	},
	"generic": {
		"rect 2 7 16 10 2",
		"M22 11v2",
	},
	// raio (carregando)
	"zap": {
		"M4 14a1 1 0 0 1-.78-1.63l9.9-10.2a.5.5 0 0 1 .86.46l-1.92 6.02A1 1 0 0 0 13 10h7a1 1 0 0 1 .78 1.63l-9.9 10.2a.5.5 0 0 1-.86-.46l1.92-6.02A1 1 0 0 0 11 14z",
	},
}

// Versões simplificadas para caixas pequenas (menos de ~12 px), onde os
// detalhes viram borrão: mesmo contorno, menos elementos internos.
var glyphSVGSmall = map[string][]string{
	"mouse":    {"rect 5 2 14 20 7", "M12 6v3"},
	"keyboard": {"rect 1 4 22 16 2", "M7 9h.01", "M12 9h.01", "M17 9h.01", "M7 15h10"},
	"headset":  {"M3 14h3a2 2 0 0 1 2 2v3a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-7a9 9 0 0 1 18 0v7a2 2 0 0 1-2 2h-1a2 2 0 0 1-2-2v-3a2 2 0 0 1 2-2h3"},
	"gamepad": {
		"M7 10v4", "M5 12h4", "M17 12h.01",
		"M17.32 5H6.68a4 4 0 0 0-3.978 3.59c-.006.052-.01.101-.017.152C2.604 9.416 2 14.456 2 16a3 3 0 0 0 3 3c1 0 1.5-.5 2-1l1.414-1.414A2 2 0 0 1 9.828 16h4.344a2 2 0 0 1 1.414.586L17 18c.5.5 1 1 2 1a3 3 0 0 0 3-3c0-1.545-.604-6.584-.685-7.258-.007-.05-.011-.1-.017-.151A4 4 0 0 0 17.32 5z",
	},
	"generic": {"rect 1 6 18 12 2", "M22 10v4"},
	"zap":     {"M4 14L14 2L12 10H20L10 22L12 14Z"},
}

func glyphKey(kind string) string {
	switch kind {
	case "Headset":
		return "headset"
	case "Mouse", "Trackball", "Touchpad":
		return "mouse"
	case "Teclado", "Teclado numérico":
		return "keyboard"
	case "Gamepad", "Controle":
		return "gamepad"
	}
	return "generic"
}

var glyphCache = map[string][]seg{}

func glyphSegs(key string, small bool) []seg {
	ck := key
	src := glyphSVG[key]
	if small {
		ck, src = key+"/p", glyphSVGSmall[key]
	}
	if s, ok := glyphCache[ck]; ok {
		return s
	}
	var out []seg
	for _, d := range src {
		if strings.HasPrefix(d, "rect ") {
			var v [5]float64
			for i, f := range strings.Fields(d)[1:] {
				v[i], _ = strconv.ParseFloat(f, 64)
			}
			d = roundRectPath(v[0], v[1], v[2], v[3], v[4])
		}
		out = append(out, parsePath(d)...)
	}
	glyphCache[ck] = out
	return out
}

func roundRectPath(x, y, w, h, r float64) string {
	r = math.Min(r, math.Min(w, h)/2)
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	return "M" + f(x+r) + " " + f(y) +
		"H" + f(x+w-r) + "A" + f(r) + " " + f(r) + " 0 0 1 " + f(x+w) + " " + f(y+r) +
		"V" + f(y+h-r) + "A" + f(r) + " " + f(r) + " 0 0 1 " + f(x+w-r) + " " + f(y+h) +
		"H" + f(x+r) + "A" + f(r) + " " + f(r) + " 0 0 1 " + f(x) + " " + f(y+h-r) +
		"V" + f(y+r) + "A" + f(r) + " " + f(r) + " 0 0 1 " + f(x+r) + " " + f(y) + "Z"
}

// ---------- parser mínimo de path SVG (M L H V C A Z, absolutos e relativos) ----------

func pathTokens(d string) []string {
	var toks []string
	i := 0
	for i < len(d) {
		c := d[i]
		switch {
		case c == ' ' || c == ',' || c == '\n' || c == '\t':
			i++
		case strings.ContainsRune("MmLlHhVvCcSsAaZz", rune(c)):
			toks = append(toks, string(c))
			i++
		default:
			j := i
			if d[j] == '-' || d[j] == '+' {
				j++
			}
			dot := false
			for j < len(d) && (d[j] >= '0' && d[j] <= '9' || d[j] == '.' && !dot) {
				if d[j] == '.' {
					dot = true
				}
				j++
			}
			if j < len(d) && (d[j] == 'e' || d[j] == 'E') {
				j++
				if j < len(d) && (d[j] == '-' || d[j] == '+') {
					j++
				}
				for j < len(d) && d[j] >= '0' && d[j] <= '9' {
					j++
				}
			}
			if j == i {
				j++
			}
			toks = append(toks, d[i:j])
			i = j
		}
	}
	return toks
}

func parsePath(d string) []seg {
	toks := pathTokens(d)
	var out []seg
	var cx, cy, sx, sy float64
	var cmd byte
	i := 0
	num := func() float64 {
		v, _ := strconv.ParseFloat(toks[i], 64)
		i++
		return v
	}
	isNum := func() bool {
		if i >= len(toks) {
			return false
		}
		c := toks[i][0]
		return c == '-' || c == '+' || c == '.' || (c >= '0' && c <= '9')
	}
	line := func(x, y float64) {
		out = append(out, seg{cx, cy, x, y})
		cx, cy = x, y
	}
	for i < len(toks) {
		if !isNum() {
			cmd = toks[i][0]
			i++
		}
		rel := cmd >= 'a'
		ox, oy := 0.0, 0.0
		if rel {
			ox, oy = cx, cy
		}
		switch cmd | 0x20 {
		case 'm':
			x, y := num()+ox, num()+oy
			cx, cy, sx, sy = x, y, x, y
			if rel {
				cmd = 'l'
			} else {
				cmd = 'L'
			}
		case 'l':
			line(num()+ox, num()+oy)
		case 'h':
			line(num()+ox, cy)
		case 'v':
			line(cx, num()+oy)
		case 'c':
			x1, y1 := num()+ox, num()+oy
			x2, y2 := num()+ox, num()+oy
			x, y := num()+ox, num()+oy
			x0, y0 := cx, cy
			const n = 12
			for k := 1; k <= n; k++ {
				t := float64(k) / n
				mt := 1 - t
				px := mt*mt*mt*x0 + 3*mt*mt*t*x1 + 3*mt*t*t*x2 + t*t*t*x
				py := mt*mt*mt*y0 + 3*mt*mt*t*y1 + 3*mt*t*t*y2 + t*t*t*y
				line(px, py)
			}
		case 'a':
			rx, ry, rot := num(), num(), num()
			large, sweep := num() != 0, num() != 0
			x, y := num()+ox, num()+oy
			for _, p := range arcPoints(cx, cy, rx, ry, rot, large, sweep, x, y) {
				line(p[0], p[1])
			}
		case 'z':
			line(sx, sy)
		default:
			i++ // comando não suportado: ignora
		}
	}
	return out
}

// conversão de arco SVG (extremos) para pontos — SVG 1.1, apêndice F.6.5
func arcPoints(x1, y1, rx, ry, rotDeg float64, large, sweep bool, x2, y2 float64) [][2]float64 {
	if rx == 0 || ry == 0 {
		return [][2]float64{{x2, y2}}
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	phi := rotDeg * math.Pi / 180
	cp, sp := math.Cos(phi), math.Sin(phi)
	dx, dy := (x1-x2)/2, (y1-y2)/2
	x1p := cp*dx + sp*dy
	y1p := -sp*dx + cp*dy
	lam := x1p*x1p/(rx*rx) + y1p*y1p/(ry*ry)
	if lam > 1 {
		s := math.Sqrt(lam)
		rx, ry = rx*s, ry*s
	}
	num := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	co := 0.0
	if den != 0 && num > 0 {
		co = math.Sqrt(num / den)
	}
	if large == sweep {
		co = -co
	}
	cxp := co * rx * y1p / ry
	cyp := -co * ry * x1p / rx
	ccx := cp*cxp - sp*cyp + (x1+x2)/2
	ccy := sp*cxp + cp*cyp + (y1+y2)/2
	ang := func(ux, uy, vx, vy float64) float64 {
		return math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
	}
	t1 := ang(1, 0, (x1p-cxp)/rx, (y1p-cyp)/ry)
	dt := ang((x1p-cxp)/rx, (y1p-cyp)/ry, (-x1p-cxp)/rx, (-y1p-cyp)/ry)
	if !sweep && dt > 0 {
		dt -= 2 * math.Pi
	} else if sweep && dt < 0 {
		dt += 2 * math.Pi
	}
	n := int(math.Ceil(math.Abs(dt) / (math.Pi / 16)))
	if n < 2 {
		n = 2
	}
	pts := make([][2]float64, 0, n)
	for k := 1; k <= n; k++ {
		t := t1 + dt*float64(k)/float64(n)
		px := cp*rx*math.Cos(t) - sp*ry*math.Sin(t) + ccx
		py := sp*rx*math.Cos(t) + cp*ry*math.Sin(t) + ccy
		pts = append(pts, [2]float64{px, py})
	}
	pts[len(pts)-1] = [2]float64{x2, y2}
	return pts
}

// ---------- rasterização ----------

func distSeg(px, py float64, s seg) float64 {
	vx, vy := s.bx-s.ax, s.by-s.ay
	wx, wy := px-s.ax, py-s.ay
	l2 := vx*vx + vy*vy
	t := 0.0
	if l2 > 0 {
		t = (wx*vx + wy*vy) / l2
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
	}
	dx, dy := wx-t*vx, wy-t*vy
	return math.Sqrt(dx*dx + dy*dy)
}

// drawGlyph desenha o glifo numa caixa quadrada (ox,oy,box) de uma imagem
// size x size, guardando a cobertura 0..1 de cada pixel.
func drawGlyph(cov []float64, size int, key string, ox, oy, box float64) {
	drawGlyphWH(cov, size, size, key, ox, oy, box)
}

// drawGlyphWH: o mesmo, numa imagem W x H.
func drawGlyphWH(cov []float64, W, H int, key string, ox, oy, box float64) {
	segs := glyphSegs(key, box < 12.5)
	scale := box / 24
	// traço um pouco mais grosso que o do Lucide (2), para ler bem na barra,
	// e nunca mais fino que 1,3 px
	half := math.Max(2.3*scale, 1.3) / 2
	x0, x1 := int(math.Floor(ox-2)), int(math.Ceil(ox+box+2))
	y0, y1 := int(math.Floor(oy-2)), int(math.Ceil(oy+box+2))
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > W {
		x1 = W
	}
	if y1 > H {
		y1 = H
	}
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			// centro do pixel no espaço 24x24
			gx := (float64(x) + 0.5 - ox) / scale
			gy := (float64(y) + 0.5 - oy) / scale
			d := math.Inf(1)
			for _, s := range segs {
				if v := distSeg(gx, gy, s); v < d {
					d = v
				}
			}
			c := half - d*scale + 0.5
			if c <= 0 {
				continue
			}
			if c > 1 {
				c = 1
			}
			if c > cov[y*W+x] {
				cov[y*W+x] = c
			}
		}
	}
}

// ---------- números (fonte Inter) ----------

//go:embed fontdata.bin
var fontData []byte

type fontGlyph struct {
	w int
	a []byte // cobertura 0..255, w*h
}

var (
	fontOnce  sync.Once
	fontSizes = map[int]map[byte]fontGlyph{}
	fontMinH  = 5
	fontMaxH  = 48
)

func loadFont() {
	fontOnce.Do(func() {
		d := fontData
		if len(d) < 5 || string(d[:4]) != "BSF1" {
			return
		}
		n, i := int(d[4]), 5
		for k := 0; k < n && i+2 <= len(d); k++ {
			h, c := int(d[i]), int(d[i+1])
			i += 2
			m := map[byte]fontGlyph{}
			for j := 0; j < c && i+2 <= len(d); j++ {
				ch, w := d[i], int(d[i+1])
				i += 2
				if i+w*h > len(d) {
					return
				}
				m[ch] = fontGlyph{w, d[i : i+w*h]}
				i += w * h
			}
			fontSizes[h] = m
		}
	})
}

func fontAt(h int) (map[byte]fontGlyph, int) {
	loadFont()
	if h < fontMinH {
		h = fontMinH
	}
	if h > fontMaxH {
		h = fontMaxH
	}
	return fontSizes[h], h
}

// numberWidth: largura em px do texto com algarismos de altura h.
func numberWidth(text string, h int) int {
	f, _ := fontAt(h)
	w := 0
	for i := 0; i < len(text); i++ {
		w += f[text[i]].w
	}
	return w
}

// drawNumber escreve o texto (algarismos, "-", "%", "~") com o topo em (x,y)
// e altura h numa imagem W x H; devolve a largura usada.
func drawNumber(cov []float64, W, H int, text string, x, y, h int) int {
	f, h := fontAt(h)
	start := x
	for i := 0; i < len(text); i++ {
		g, ok := f[text[i]]
		if !ok {
			continue
		}
		for gy := 0; gy < h; gy++ {
			Y := y + gy
			if Y < 0 || Y >= H {
				continue
			}
			for gx := 0; gx < g.w; gx++ {
				X := x + gx
				if X < 0 || X >= W {
					continue
				}
				c := float64(g.a[gy*g.w+gx]) / 255
				if c > cov[Y*W+X] {
					cov[Y*W+X] = c
				}
			}
		}
		x += g.w
	}
	return x - start
}

// Cores das porcentagens (iguais às das imagens de referência).
func levelColor(level int) uint32 {
	switch {
	case level <= 20:
		return 0xF87171 // vermelho
	case level <= 50:
		return 0xFACC15 // amarelo
	default:
		return 0x4ADE80 // verde
	}
}

type iconOpts struct {
	Size      int
	Kind      string
	Text      string // "" = só o desenho
	FG        uint32 // cor do desenho (RGB)
	TextColor uint32 // cor do número (RGB)
	OnlyText  bool   // só o número, o maior possível
}

// renderIcon devolve pixels ARGB pré-multiplicados (linha a linha, de cima).
func renderIcon(o iconOpts) []uint32 {
	size := o.Size
	glyphCov := make([]float64, size*size)
	textCov := make([]float64, size*size)

	switch {
	case o.Text == "":
		pad := math.Max(1, float64(size)/16)
		drawGlyph(glyphCov, size, glyphKey(o.Kind), pad, pad, float64(size)-2*pad)
	case o.OnlyText:
		// o maior número que cabe na largura (e em ~70% da altura)
		h := int(float64(size) * 0.7)
		for h > fontMinH && numberWidth(o.Text, h) > size {
			h--
		}
		w := numberWidth(o.Text, h)
		drawNumber(textCov, size, size, o.Text, (size-w)/2, (size-h)/2, h)
	default:
		// número embaixo (até ~45% da altura), desenho em cima
		h := int(math.Round(float64(size) * 0.42))
		for h > fontMinH && numberWidth(o.Text, h) > size {
			h--
		}
		gap := 1
		if size >= 24 {
			gap = 2
		}
		glyphH := size - h - gap
		ox := math.Round((float64(size) - float64(glyphH)) / 2)
		drawGlyph(glyphCov, size, glyphKey(o.Kind), ox, 0, float64(glyphH))
		w := numberWidth(o.Text, h)
		drawNumber(textCov, size, size, o.Text, (size-w)/2, size-h, h)
	}

	px := make([]uint32, size*size)
	for i := range px {
		c, col := glyphCov[i], o.FG
		if textCov[i] > c {
			c, col = textCov[i], o.TextColor
		}
		px[i] = premul(col, c)
	}
	return px
}

// premul: cor RGB com cobertura c → ARGB pré-multiplicado.
func premul(col uint32, c float64) uint32 {
	if c <= 0 {
		return 0
	}
	if c > 1 {
		c = 1
	}
	a := uint32(math.Round(c * 255))
	r := (col >> 16 & 0xFF) * a / 255
	g := (col >> 8 & 0xFF) * a / 255
	b := (col & 0xFF) * a / 255
	return a<<24 | r<<16 | g<<8 | b
}
