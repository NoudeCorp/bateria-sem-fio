//go:build windows

// Bateria Sem Fio — mostra na bandeja do Windows a bateria de mouses,
// teclados e fones sem fio (Bluetooth e receptores Logitech).
package main

import (
	"fmt"
	"hash/fnv"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	WM_TRAY      = WM_APP + 1
	WM_SCAN_DONE = WM_APP + 2
	mainUID      = 1
	timerID      = 1

	idRefresh    = 1000
	idPerDevice  = 1001
	idAutostart  = 1002
	idOpenLog    = 1003
	idExit       = 1004
	idBtSettings = 1005
	idTaskbar    = 1006
	idDiag       = 1007
	idColored    = 1008
	idOnlyNumber = 1009
	idTaskbarBar = 1010
	idBarReset   = 1011
	idThreshold  = 1100 // + %
	idInterval   = 1200 // + índice
	idBarScale   = 1300 // + %
	idEstCharged = 1400 // + índice
	idEstPaused  = 1450 // + índice
	idDevice     = 2000
)

var intervals = []int{30, 60, 120, 300}
var thresholds = []int{10, 15, 20, 30}

var barScales = []struct {
	pct   int
	label string
}{{85, "Pequeno"}, {100, "Normal"}, {120, "Grande"}, {140, "Muito grande"}}

var (
	hwnd           uintptr
	settings       Settings
	taskbarCreated uint32

	devMu       sync.Mutex
	devices     []Device
	lastScan    time.Time
	scannedOnce bool
	scanning    atomic.Bool

	active  = map[uint32]uintptr{} // uid -> hIcon atual
	alerted = map[string]int{}     // key -> último limite avisado
)

func pctText(d Device) string {
	if !d.Connected {
		return "desconectado"
	}
	if d.Level < 0 {
		if d.Charging {
			return "carregando"
		}
		if d.Source == "Estimativa" {
			return "sem estimativa ainda (use no Bluetooth uma vez ou marque como carregado)"
		}
		return "aguardando dados"
	}
	if d.Source == "Estimativa" {
		if d.Paused {
			return fmt.Sprintf("~%d%% (estimado, pausado)", d.Level)
		}
		return fmt.Sprintf("~%d%% (estimado)", d.Level)
	}
	s := fmt.Sprintf("%d%%", d.Level)
	if d.Approx {
		s = "~" + s
	}
	if d.Charging {
		s += " (carregando)"
	}
	return s
}

// uidFor: identificador estável do ícone (o mesmo a cada vez que o app abre,
// para o Windows lembrar se o ícone fica visível ou nos ocultos).
func uidFor(key string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(key))
	return 100 + h.Sum32()%0x7FFFFF00
}

func notify(op uintptr, nid *NOTIFYICONDATAW) bool {
	nid.CbSize = uint32(unsafe.Sizeof(*nid))
	nid.HWnd = hwnd
	r, _, _ := pShellNotifyIconW.Call(op, uintptr(unsafe.Pointer(nid)))
	return r != 0
}

func setIcon(uid uint32, level int, connected bool, kind, tip string) {
	hIcon := makeIcon(level, connected, kind)
	nid := NOTIFYICONDATAW{UID: uid, UFlags: NIF_MESSAGE | NIF_ICON | NIF_TIP | NIF_SHOWTIP,
		UCallbackMessage: WM_TRAY, HIcon: hIcon}
	copyU16(nid.SzTip[:], tip)
	old, exists := active[uid]
	ok := false
	if exists {
		ok = notify(NIM_MODIFY, &nid)
	}
	if !ok {
		ok = notify(NIM_ADD, &nid)
	}
	if exists && old != 0 {
		pDestroyIcon.Call(old)
	}
	active[uid] = hIcon
	if !ok {
		logf("Shell_NotifyIcon falhou (uid %d)", uid)
	}
}

func removeIcon(uid uint32) {
	nid := NOTIFYICONDATAW{UID: uid}
	notify(NIM_DELETE, &nid)
	if h := active[uid]; h != 0 {
		pDestroyIcon.Call(h)
	}
	delete(active, uid)
}

func balloon(uid uint32, title, msg string) {
	nid := NOTIFYICONDATAW{UID: uid, UFlags: NIF_INFO, DwInfoFlags: NIIF_WARNING}
	copyU16(nid.SzInfoTitle[:], title)
	copyU16(nid.SzInfo[:], msg)
	notify(NIM_MODIFY, &nid)
}

func truncTip(s string) string {
	r := []rune(s)
	if len(r) > 120 {
		return string(r[:117]) + "..."
	}
	return s
}

// applyDevices sincroniza os ícones da bandeja com a lista atual.
func applyDevices() {
	devMu.Lock()
	devs := append([]Device(nil), devices...)
	done := scannedOnce
	devMu.Unlock()

	var conn []Device
	for _, d := range devs {
		if d.Connected && d.Level >= 0 {
			conn = append(conn, d)
		}
	}

	updateBar(conn)

	desired := map[uint32]bool{}
	alertUID := map[string]uint32{}
	// com a faixa na barra de tarefas, a bandeja fica só com o ícone principal
	if settings.PerDevice && !settings.TaskbarBar && len(conn) > 0 {
		for _, d := range conn {
			uid := uidFor(d.Key)
			desired[uid] = true
			alertUID[d.Key] = uid
			setIcon(uid, d.Level, true, d.Kind, truncTip(d.Label()+": "+pctText(d)))
		}
	} else {
		desired[mainUID] = true
		level, kind := -1, ""
		var lines []string
		for _, d := range conn {
			alertUID[d.Key] = mainUID
			if level < 0 || d.Level < level {
				level, kind = d.Level, d.Kind
			}
			lines = append(lines, d.Label()+": "+pctText(d))
		}
		tip := strings.Join(lines, "\n")
		switch {
		case !done:
			tip = "Procurando dispositivos sem fio..."
		case len(conn) == 0:
			tip = "Nenhum dispositivo sem fio com bateria encontrado"
		}
		setIcon(mainUID, level, len(conn) > 0, kind, truncTip(tip))
	}
	for uid := range active {
		if !desired[uid] {
			removeIcon(uid)
		}
	}

	// avisos de bateria baixa
	for _, d := range conn {
		limits := []int{settings.AlertThreshold, 5}
		if d.Charging || d.Level > settings.AlertThreshold+5 {
			delete(alerted, d.Key)
			continue
		}
		for _, lim := range limits {
			if d.Level <= lim && (alerted[d.Key] == 0 || lim < alerted[d.Key]) {
				alerted[d.Key] = lim
				title := "Bateria baixa"
				if lim <= 5 {
					title = "Bateria quase acabando!"
				}
				msg := fmt.Sprintf("%s está com %d%% de bateria.", d.Label(), d.Level)
				if d.Source == "Estimativa" {
					msg = fmt.Sprintf("%s deve estar com cerca de %d%% de bateria (estimativa).", d.Label(), d.Level)
				}
				balloon(alertUID[d.Key], title, msg)
				logf("aviso: %s %d%%", d.Label(), d.Level)
			}
		}
	}
}

func startScan() {
	if !scanning.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logf("ERRO na varredura: %v", r)
			}
			scanning.Store(false)
			pPostMessageW.Call(hwnd, WM_SCAN_DONE, 0, 0)
		}()
		start := time.Now()
		devs := scanAll()
		for _, d := range devs {
			logf("  %-30s %-12s %s", d.Label(), d.Source, pctText(d))
		}
		logf("varredura concluída em %v", time.Since(start).Round(time.Millisecond))
		devMu.Lock()
		devices = devs
		lastScan = time.Now()
		scannedOnce = true
		devMu.Unlock()
	}()
}

func resetTimer() {
	pKillTimer.Call(hwnd, timerID)
	pSetTimer.Call(hwnd, timerID, uintptr(settings.IntervalSec*1000), 0)
}

func appendMenu(m uintptr, flags uint32, id uintptr, text string) {
	pAppendMenuW.Call(m, uintptr(flags), id, uintptr(unsafe.Pointer(u16(text))))
}

func showMenu() {
	devMu.Lock()
	devs := append([]Device(nil), devices...)
	ls := lastScan
	devMu.Unlock()

	m, _, _ := pCreatePopupMenu.Call()
	defer pDestroyMenu.Call(m)
	var menuBitmaps []uintptr
	defer func() {
		for _, b := range menuBitmaps {
			pDeleteObject.Call(b)
		}
	}()

	if len(devs) == 0 {
		appendMenu(m, MF_GRAYED, idDevice, "Nenhum dispositivo encontrado")
	}
	for i, d := range devs {
		flags := uint32(MF_STRING)
		if !d.Connected {
			flags |= MF_GRAYED
		}
		id := uintptr(idDevice + i)
		appendMenu(m, flags, id, fmt.Sprintf("%s  —  %s", d.Label(), pctText(d)))
		if bmp := menuBitmap(d.Kind); bmp != 0 {
			mii := MENUITEMINFOW{FMask: MIIM_BITMAP, HbmpItem: bmp}
			mii.CbSize = uint32(unsafe.Sizeof(mii))
			pSetMenuItemInfoW.Call(m, id, 0, uintptr(unsafe.Pointer(&mii)))
			menuBitmaps = append(menuBitmaps, bmp)
		}
	}
	if !ls.IsZero() {
		appendMenu(m, MF_GRAYED, idDevice+999, "Atualizado às "+ls.Format("15:04:05"))
	}
	appendMenu(m, MF_SEPARATOR, 0, "")
	appendMenu(m, MF_STRING, idRefresh, "Atualizar agora")

	chk := func(b bool) uint32 {
		if b {
			return MF_CHECKED
		}
		return 0
	}
	// estimativas (receptores que não informam a bateria)
	if cfgs := estConfigs(); len(cfgs) > 0 {
		appendMenu(m, MF_SEPARATOR, 0, "")
		for i, c := range cfgs {
			appendMenu(m, MF_STRING|chk(estIsPaused(c.ID)), uintptr(idEstPaused+i), "Desliguei o "+c.Name+" (pausar estimativa)")
			appendMenu(m, MF_STRING, uintptr(idEstCharged+i), "Carreguei o "+c.Name+" (marcar 100%)")
		}
	}
	appendMenu(m, MF_SEPARATOR, 0, "")

	appendMenu(m, MF_STRING|chk(settings.TaskbarBar), idTaskbarBar, "Mostrar na barra de tarefas (desenho + %)")
	subS, _, _ := pCreatePopupMenu.Call()
	for _, s := range barScales {
		appendMenu(subS, MF_STRING|chk(settings.BarScale == s.pct), uintptr(idBarScale+s.pct), s.label)
	}
	appendMenu(m, MF_POPUP, subS, "Tamanho da faixa")
	appendMenu(m, MF_STRING, idBarReset, "Voltar a faixa para a posição padrão")
	if !settings.TaskbarBar {
		appendMenu(m, MF_STRING|chk(settings.PerDevice), idPerDevice, "Um ícone para cada dispositivo (na bandeja)")
	}
	appendMenu(m, MF_STRING|chk(settings.Colored), idColored, "Porcentagem colorida (verde / amarelo / vermelho)")
	appendMenu(m, MF_STRING|chk(settings.OnlyNumber), idOnlyNumber, "Só a porcentagem no ícone (número maior)")

	sub, _, _ := pCreatePopupMenu.Call()
	for _, t := range thresholds {
		appendMenu(sub, MF_STRING|chk(settings.AlertThreshold == t), uintptr(idThreshold+t), fmt.Sprintf("%d%%", t))
	}
	appendMenu(m, MF_POPUP, sub, "Avisar quando a bateria chegar a")

	sub2, _, _ := pCreatePopupMenu.Call()
	for i, s := range intervals {
		label := fmt.Sprintf("%d segundos", s)
		if s >= 60 {
			label = fmt.Sprintf("%d minuto(s)", s/60)
		}
		appendMenu(sub2, MF_STRING|chk(settings.IntervalSec == s), uintptr(idInterval+i), label)
	}
	appendMenu(m, MF_POPUP, sub2, "Atualizar a cada")

	appendMenu(m, MF_STRING|chk(autostartEnabled()), idAutostart, "Iniciar com o Windows")
	appendMenu(m, MF_SEPARATOR, 0, "")
	appendMenu(m, MF_STRING, idDiag, "Não achou seu periférico? Diagnosticar...")
	appendMenu(m, MF_STRING, idBtSettings, "Abrir configurações de Bluetooth")
	appendMenu(m, MF_STRING, idTaskbar, "Fixar ícones na barra de tarefas...")
	appendMenu(m, MF_STRING, idOpenLog, "Abrir log de diagnóstico")
	appendMenu(m, MF_SEPARATOR, 0, "")
	appendMenu(m, MF_STRING, idExit, "Sair")

	var pt POINT
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForegroundWindow.Call(hwnd)
	cmd, _, _ := pTrackPopupMenu.Call(m, TPM_RIGHTBUTTON|TPM_RETURNCMD|TPM_NONOTIFY,
		uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	pPostMessageW.Call(hwnd, WM_NULL, 0, 0)
	handleCommand(int(cmd))
}

func shellOpen(target string) {
	pShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16(target))), 0, 0, 1)
}

func handleCommand(cmd int) {
	switch {
	case cmd == idRefresh:
		startScan()
	case cmd == idPerDevice:
		settings.PerDevice = !settings.PerDevice
		saveSettings(settings)
		applyDevices()
	case cmd == idColored:
		settings.Colored = !settings.Colored
		saveSettings(settings)
		applyDevices()
	case cmd == idOnlyNumber:
		settings.OnlyNumber = !settings.OnlyNumber
		saveSettings(settings)
		applyDevices()
	case cmd == idTaskbarBar:
		settings.TaskbarBar = !settings.TaskbarBar
		saveSettings(settings)
		applyDevices()
	case cmd == idBarReset:
		settings.BarOffset = -1
		saveSettings(settings)
		redrawBar()
	case cmd > idBarScale && cmd < idBarScale+100:
		settings.BarScale = cmd - idBarScale
		saveSettings(settings)
		redrawBar()
	case cmd >= idEstPaused && cmd < idEstPaused+50:
		estTogglePaused(cmd - idEstPaused)
		startScan()
	case cmd >= idEstCharged && cmd < idEstCharged+50:
		estMarkCharged(cmd - idEstCharged)
		startScan()
	case cmd == idAutostart:
		setAutostart(!autostartEnabled())
	case cmd == idOpenLog:
		shellOpen(logPath())
	case cmd == idDiag:
		openDiag()
	case cmd == idBtSettings:
		shellOpen("ms-settings:bluetooth")
	case cmd == idTaskbar:
		shellOpen("ms-settings:taskbar")
	case cmd == idExit:
		pDestroyWindow.Call(hwnd)
	case cmd > idThreshold && cmd < idThreshold+100:
		settings.AlertThreshold = cmd - idThreshold
		saveSettings(settings)
		alerted = map[string]int{}
		applyDevices()
	case cmd >= idInterval && cmd < idInterval+len(intervals):
		settings.IntervalSec = intervals[cmd-idInterval]
		saveSettings(settings)
		resetTimer()
	}
}

func wndProc(h, msg, wParam, lParam uintptr) uintptr {
	switch uint32(msg) {
	case WM_TRAY:
		switch loword(lParam) {
		case WM_LBUTTONUP, WM_RBUTTONUP, WM_CONTEXTMENU:
			showMenu()
		}
		return 0
	case WM_SETTINGCHANGE: // tema claro/escuro mudou: redesenha os ícones
		applyDevices()
	case WM_DISPLAYCHANGE:
		redrawBar()
	case WM_SCAN_DONE:
		applyDevices()
		return 0
	case WM_TIMER:
		if wParam == barTimerID {
			barTick()
		} else {
			startScan()
		}
		return 0
	case WM_DESTROY:
		pKillTimer.Call(hwnd, barTimerID)
		if barHwnd != 0 {
			pDestroyWindow.Call(barHwnd)
		}
		for uid := range active {
			removeIcon(uid)
		}
		pPostQuitMessage.Call(0)
		return 0
	}
	if taskbarCreated != 0 && uint32(msg) == taskbarCreated {
		// o Explorer reiniciou: os ícones precisam ser recriados
		for uid := range active {
			delete(active, uid)
		}
		applyDevices()
		redrawBar()
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(h, msg, wParam, lParam)
	return r
}

func main() {
	runtime.LockOSThread()

	_, _, e := pCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(u16(`Local\BateriaSemFioTray`))))
	if e == syscall.Errno(ERROR_ALREADY_EXISTS) {
		pMessageBoxW.Call(0, uintptr(unsafe.Pointer(u16("O Bateria Sem Fio já está aberto na bandeja (perto do relógio)."))),
			uintptr(unsafe.Pointer(u16("Bateria Sem Fio"))), 0x40)
		return
	}

	pSetProcessDPIAware.Call()
	initLog()
	logf("==== Bateria Sem Fio iniciado (%s/%s) ====", runtime.GOOS, runtime.GOARCH)
	settings = loadSettings()
	if settings.IntervalSec < 10 {
		settings.IntervalSec = 60
	}
	if settings.BarScale < 50 || settings.BarScale > 200 {
		settings.BarScale = 100
	}

	hInst, _, _ := pGetModuleHandleW.Call(0)
	className := u16("BateriaSemFioWnd")
	wc := WNDCLASSEXW{LpfnWndProc: syscall.NewCallback(wndProc), HInstance: hInst, LpszClassName: className}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	if r, _, err := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		logf("RegisterClassEx falhou: %v", err)
		return
	}
	hwnd, _, _ = pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(u16("Bateria Sem Fio"))),
		WS_OVERLAPPEDWINDOW, 0, 0, 0, 0, 0, 0, hInst, 0)
	if hwnd == 0 {
		logf("CreateWindowEx falhou")
		return
	}
	t, _, _ := pRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(u16("TaskbarCreated"))))
	taskbarCreated = uint32(t)

	createBar(hInst)
	applyDevices() // ícone "procurando..."
	startScan()
	resetTimer()
	pSetTimer.Call(hwnd, barTimerID, 1000, 0)

	var msg MSG
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
	logf("encerrado")
}
