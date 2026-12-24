//go:build windows

package main

// Faixa na barra de tarefas: uma janelinha transparente, sempre por cima,
// posicionada sobre a barra de tarefas à esquerda da área de notificação
// (a setinha ^ dos ícones ocultos), mostrando "[desenho] 30%  [desenho] 93%".
// Pode ser arrastada para os lados; um clique abre o menu.

import (
	"fmt"
	"math"
	"strings"
	"syscall"
	"unsafe"
)

const barTimerID = 2

var (
	barHwnd   uintptr
	barItems  []barItem
	barW      int
	barH      int
	barShown  bool
	barReason string
	barLastX  int32
	barLastY  int32

	barDragging    bool
	barMoved       bool
	barDragStartX  int32
	barDragStartOf int
)

func barLog(reason string) {
	if reason != barReason {
		barReason = reason
		logf("faixa: %s", reason)
	}
}

func hideBar(reason string) {
	barLog(reason)
	if barHwnd != 0 && barShown {
		pShowWindow.Call(barHwnd, SW_HIDE)
	}
	barShown = false
}

func createBar(hInst uintptr) {
	cls := u16("BateriaSemFioBar")
	cur, _, _ := pLoadCursorW.Call(0, IDC_ARROW)
	wc := WNDCLASSEXW{LpfnWndProc: syscall.NewCallback(barProc), HInstance: hInst, LpszClassName: cls, HCursor: cur}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	barHwnd, _, _ = pCreateWindowExW.Call(WS_EX_LAYERED|WS_EX_TOOLWINDOW|WS_EX_TOPMOST|WS_EX_NOACTIVATE,
		uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16("Bateria Sem Fio"))), WS_POPUP,
		0, 0, 1, 1, 0, 0, hInst, 0)
	if barHwnd == 0 {
		logf("faixa: CreateWindowEx falhou")
	}
}

// taskbarRect: retângulo da barra de tarefas principal.
func taskbarRect() (RECT, uintptr, bool) {
	var r RECT
	tb, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(u16("Shell_TrayWnd"))), 0)
	if tb == 0 {
		return r, 0, false
	}
	ok, _, _ := pGetWindowRect.Call(tb, uintptr(unsafe.Pointer(&r)))
	return r, tb, ok != 0 && r.Right > r.Left && r.Bottom > r.Top
}

// defaultBarOffset: distância da borda direita da barra até o começo da área
// de notificação (onde fica a setinha ^), para a faixa ficar logo à esquerda.
func defaultBarOffset(tbR RECT, tb uintptr) int {
	H := int(tbR.Bottom - tbR.Top)
	if n, _, _ := pFindWindowExW.Call(tb, 0, uintptr(unsafe.Pointer(u16("TrayNotifyWnd"))), 0); n != 0 {
		var r RECT
		if ok, _, _ := pGetWindowRect.Call(n, uintptr(unsafe.Pointer(&r))); ok != 0 && r.Left > tbR.Left && r.Left < tbR.Right {
			return int(tbR.Right-r.Left) + H/8
		}
	}
	// Windows 11 novo (sem TrayNotifyWnd): relógio + ícones ≈ 5,4 alturas
	return int(math.Round(float64(H) * 5.4))
}

func barOffset(tbR RECT, tb uintptr) int {
	if settings.BarOffset >= 0 {
		return settings.BarOffset
	}
	return defaultBarOffset(tbR, tb)
}

// makeDIBWH: bitmap 32 bits top-down W x H com os pixels pré-multiplicados.
func makeDIBWH(px []uint32, W, H int) uintptr {
	bi := BITMAPINFO{Header: BITMAPINFOHEADER{BiWidth: int32(W), BiHeight: -int32(H), BiPlanes: 1, BiBitCount: 32}}
	bi.Header.BiSize = uint32(unsafe.Sizeof(bi.Header))
	var bits unsafe.Pointer
	hbm, _, _ := pCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbm == 0 || bits == nil {
		return 0
	}
	copy(unsafe.Slice((*uint32)(bits), W*H), px)
	return hbm
}

// updateBar recebe a lista de periféricos com bateria conhecida.
func updateBar(devs []Device) {
	if barHwnd == 0 {
		return
	}
	if !settings.TaskbarBar {
		barItems = nil
		hideBar("desligada no menu")
		return
	}
	light := lightTaskbar()
	var items []barItem
	for _, d := range devs {
		if !d.Connected || d.Level < 0 {
			continue
		}
		t := fmt.Sprintf("%d%%", d.Level)
		if d.Approx {
			t = "~" + t
		}
		it := barItem{Kind: d.Kind, Text: t, Charging: d.Charging}
		if settings.Colored {
			it.Color = levelColor(d.Level)
			if light {
				it.Color = map[uint32]uint32{0x4ADE80: 0x15803D, 0xFACC15: 0xA16207, 0xF87171: 0xB91C1C}[it.Color]
			}
		}
		items = append(items, it)
	}
	barItems = items
	redrawBar()
}

// redrawBar desenha e posiciona a faixa (ou a esconde, dizendo o motivo no log).
func redrawBar() {
	if barHwnd == 0 {
		return
	}
	if !settings.TaskbarBar {
		hideBar("desligada no menu")
		return
	}
	if len(barItems) == 0 {
		hideBar("nenhum dispositivo com bateria para mostrar")
		return
	}
	tbR, tb, ok := taskbarRect()
	if !ok {
		hideBar("barra de tarefas não encontrada/oculta")
		return
	}
	tbW, H := int(tbR.Right-tbR.Left), int(tbR.Bottom-tbR.Top)
	if H > tbW {
		hideBar("barra de tarefas vertical (não suportada)")
		return
	}
	if fs, why := fullscreenActive(); fs {
		hideBar("escondida: tela cheia (" + why + ")")
		return
	}

	fg := uint32(0xFFFFFF)
	if lightTaskbar() {
		fg = 0x000000
	}
	scale := float64(settings.BarScale) / 100
	if scale <= 0 {
		scale = 1
	}
	W, px, _ := renderBar(barItems, H, fg, scale)
	// muitos periféricos: diminui até caber em ~35% da barra
	for float64(W) > float64(tbW)*0.35 && scale > 0.6 {
		scale -= 0.05
		W, px, _ = renderBar(barItems, H, fg, scale)
	}

	off := barOffset(tbR, tb)
	if off > tbW-W {
		off = tbW - W
	}
	if off < 0 {
		off = 0
	}
	x := tbR.Right - int32(off) - int32(W)
	y := tbR.Top

	hbm := makeDIBWH(px, W, H)
	if hbm == 0 {
		hideBar("falha ao criar o bitmap")
		return
	}
	screen, _, _ := pGetDC.Call(0)
	defer pReleaseDC.Call(0, screen)
	mem, _, _ := pCreateCompatibleDC.Call(screen)
	defer pDeleteDC.Call(mem)
	defer pDeleteObject.Call(hbm)
	old, _, _ := pSelectObject.Call(mem, hbm)
	defer pSelectObject.Call(mem, old)

	dst := POINT{x, y}
	sz := SIZE{int32(W), int32(H)}
	src := POINT{}
	blend := BLENDFUNCTION{SourceConstantAlpha: 255, AlphaFormat: AC_SRC_ALPHA}
	r, _, err := pUpdateLayeredWindow.Call(barHwnd, screen, uintptr(unsafe.Pointer(&dst)), uintptr(unsafe.Pointer(&sz)),
		mem, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), ULW_ALPHA)
	if r == 0 {
		hideBar(fmt.Sprintf("UpdateLayeredWindow falhou: %v", err))
		return
	}
	pSetWindowPos.Call(barHwnd, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
	if !barShown {
		pShowWindow.Call(barHwnd, SW_SHOWNOACTIVATE)
	}
	barShown, barW, barH, barLastX, barLastY = true, W, H, x, y
	barLog(fmt.Sprintf("visível em x=%d y=%d (%dx%d), barra %v", x, y, W, H, tbR))
}

// barTick (a cada 1 s): reaparece/some com tela cheia, acompanha mudanças da
// barra de tarefas e se mantém por cima dela.
func barTick() {
	if barHwnd == 0 || barDragging || !settings.TaskbarBar || len(barItems) == 0 {
		return
	}
	fs, _ := fullscreenActive()
	tbR, _, ok := taskbarRect()
	if fs || !ok || !barShown || int(tbR.Bottom-tbR.Top) != barH || tbR.Top != barLastY {
		redrawBar()
		return
	}
	pSetWindowPos.Call(barHwnd, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
}

func windowClass(h uintptr) string {
	buf := make([]uint16, 64)
	pGetClassNameW.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

// fullscreenActive: jogo/vídeo em tela cheia ou apresentação. Janelas apenas
// maximizadas não contam (elas não cobrem a barra de tarefas).
func fullscreenActive() (bool, string) {
	var st uint32
	if r, _, _ := pSHQueryUserNotificationState.Call(uintptr(unsafe.Pointer(&st))); r == 0 {
		if st == 3 || st == 4 { // jogo Direct3D em tela cheia / modo apresentação
			return true, fmt.Sprintf("estado do Windows %d", st)
		}
	}
	fg, _, _ := pGetForegroundWindow.Call()
	if fg == 0 || fg == barHwnd || fg == hwnd {
		return false, ""
	}
	switch strings.ToLower(windowClass(fg)) {
	case "progman", "workerw", "shell_traywnd", "shell_secondarytraywnd", "notifyiconoverflowwindow",
		"toplevelwindowforoverflowxamlisland", "windows.ui.core.corewindow", "xamlexplorerhostislandwindow":
		return false, "" // área de trabalho, barra de tarefas, menu Iniciar...
	}
	if v, _, _ := pIsWindowVisible.Call(fg); v == 0 {
		return false, ""
	}
	var wr RECT
	if ok, _, _ := pGetWindowRect.Call(fg, uintptr(unsafe.Pointer(&wr))); ok == 0 {
		return false, ""
	}
	mon, _, _ := pMonitorFromWindow.Call(fg, MONITOR_DEFAULTTONEAREST)
	mi := MONITORINFO{}
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	if ok, _, _ := pGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); ok == 0 {
		return false, ""
	}
	m := mi.RcMonitor
	if wr.Left <= m.Left && wr.Top <= m.Top && wr.Right >= m.Right && wr.Bottom >= m.Bottom {
		return true, fmt.Sprintf("janela \"%s\" cobre o monitor", windowClass(fg))
	}
	return false, ""
}

func barProc(h, msg, wParam, lParam uintptr) uintptr {
	switch uint32(msg) {
	case WM_MOUSEACTIVATE:
		return MA_NOACTIVATE
	case WM_LBUTTONDOWN:
		var pt POINT
		pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		tbR, tb, _ := taskbarRect()
		barDragging, barMoved = true, false
		barDragStartX, barDragStartOf = pt.X, barOffset(tbR, tb)
		pSetCapture.Call(h)
		return 0
	case WM_MOUSEMOVE:
		if !barDragging {
			break
		}
		var pt POINT
		pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		dx := int(pt.X - barDragStartX)
		if !barMoved && (dx > 3 || dx < -3) {
			barMoved = true
		}
		if barMoved {
			tbR, _, ok := taskbarRect()
			if !ok {
				break
			}
			off := barDragStartOf - dx
			if max := int(tbR.Right-tbR.Left) - barW; off > max {
				off = max
			}
			if off < 0 {
				off = 0
			}
			settings.BarOffset = off
			x := tbR.Right - int32(off) - int32(barW)
			pSetWindowPos.Call(h, HWND_TOPMOST, uintptr(x), uintptr(tbR.Top), 0, 0, SWP_NOSIZE|SWP_NOACTIVATE)
			barLastX = x
		}
		return 0
	case WM_LBUTTONUP:
		if barDragging {
			barDragging = false
			pReleaseCapture.Call()
			if barMoved {
				saveSettings(settings)
				logf("faixa: movida (distância da direita = %d px)", settings.BarOffset)
				return 0
			}
		}
		showMenu()
		return 0
	case WM_RBUTTONUP:
		showMenu()
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(h, msg, wParam, lParam)
	return r
}
