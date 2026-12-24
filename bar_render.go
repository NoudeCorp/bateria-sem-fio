package main

// Desenho da faixa da barra de tarefas: "[desenho] 30%  [desenho] 93%".
// Sem dependência do Windows, para poder ser testado em qualquer sistema.

import "math"

type barItem struct {
	Kind     string
	Text     string // "93%", "~47%"
	Charging bool
	Color    uint32 // cor do número; 0 = mesma do desenho
}

// pickFontSize: altura de algarismo disponível mais próxima.
func pickFontSize(h float64) int {
	n := int(math.Round(h))
	if n < fontMinH {
		n = fontMinH
	}
	if n > fontMaxH {
		n = fontMaxH
	}
	return n
}

func textWidth(text string, h int) int { return numberWidth(text, h) }

// layer: cobertura + cor por pixel; cada novo traço fica por cima onde cobre mais.
type layer struct {
	W, H int
	cov  []float64
	col  []uint32
	tmp  []float64
}

func newLayer(W, H int) *layer {
	return &layer{W: W, H: H, cov: make([]float64, W*H), col: make([]uint32, W*H), tmp: make([]float64, W*H)}
}

func (l *layer) merge(color uint32) {
	for i, c := range l.tmp {
		if c > l.cov[i] {
			l.cov[i], l.col[i] = c, color
		}
		l.tmp[i] = 0
	}
}

func drawText(l *layer, text string, x, y, h int, color uint32) int {
	w := drawNumber(l.tmp, l.W, l.H, text, x, y, h)
	l.merge(color)
	return w
}

// barMetrics: tamanhos da faixa para uma barra de altura H.
//
//	capH: altura dos algarismos; g: lado do desenho; gapIn: desenho→número;
//	gapOut: espaço entre um periférico e o próximo; pad: margem nas pontas.
func barMetrics(H int, scale float64) (capH int, g, gapIn, gapOut, pad float64) {
	if scale <= 0 {
		scale = 1
	}
	c := float64(H) * 0.30 * scale
	// o desenho (1,6 × número) não pode passar de 92% da altura
	if c*1.6 > float64(H)*0.92 {
		c = float64(H) * 0.92 / 1.6
	}
	capH = pickFontSize(c)
	g = math.Round(float64(capH) * 1.6)
	gapIn = math.Round(float64(capH) * 0.35)
	gapOut = math.Round(float64(capH) * 1.1)
	pad = math.Round(float64(capH) * 0.4)
	return
}

func barItemWidth(it barItem, capH int, g, gapIn float64) float64 {
	w := g + gapIn + float64(textWidth(it.Text, capH))
	if it.Charging {
		w += math.Round(float64(capH)*0.15) + math.Round(float64(capH)*1.1)
	}
	return w
}

// renderBar devolve a largura, os pixels ARGB pré-multiplicados (W x H) e,
// para cada item, o intervalo [x0, x1) que ele ocupa.
func renderBar(items []barItem, H int, fg uint32, scale float64) (int, []uint32, [][2]int) {
	capH, g, gapIn, gapOut, pad := barMetrics(H, scale)
	W := pad * 2
	for i, it := range items {
		if i > 0 {
			W += gapOut
		}
		W += barItemWidth(it, capH, g, gapIn)
	}
	Wi := int(math.Ceil(W))
	if Wi < 1 {
		Wi = 1
	}
	l := newLayer(Wi, H)
	var hits [][2]int
	x := pad
	for i, it := range items {
		if i > 0 {
			x += gapOut
		}
		x0 := x
		gy := math.Round((float64(H) - g) / 2)
		drawGlyphWH(l.tmp, Wi, H, glyphKey(it.Kind), x, gy, g)
		l.merge(fg)
		x += g + gapIn
		col := it.Color
		if col == 0 {
			col = fg
		}
		ty := int(math.Round((float64(H) - float64(capH)) / 2))
		x += float64(drawText(l, it.Text, int(x), ty, capH, col))
		if it.Charging {
			x += math.Round(float64(capH) * 0.15)
			z := math.Round(float64(capH) * 1.1)
			drawGlyphWH(l.tmp, Wi, H, "zap", x, math.Round((float64(H)-z)/2), z)
			l.merge(col)
			x += z
		}
		hits = append(hits, [2]int{int(x0), int(math.Ceil(x))})
	}
	px := make([]uint32, Wi*H)
	for i := range px {
		px[i] = premul(l.col[i], l.cov[i])
	}
	return Wi, px, hits
}
