//go:build windows

package main

import (
	"strconv"
	"unsafe"
)

func kindEmoji(kind string) string {
	switch kind {
	case "Headset":
		return "🎧"
	case "Mouse", "Trackball", "Touchpad":
		return "🖱"
	case "Teclado", "Teclado numérico":
		return "⌨"
	case "Gamepad", "Controle":
		return "🎮"
	}
	return "🔋"
}

// Barra de tarefas clara → desenha em preto; escura → em branco.
func lightTaskbar() bool {
	return regGetDWORD(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, "SystemUsesLightTheme", 0) != 0
}

// bitmap 32 bits com alfa (top-down) a partir dos pixels pré-multiplicados
func makeDIB(px []uint32, size int) uintptr {
	bi := BITMAPINFO{Header: BITMAPINFOHEADER{
		BiWidth: int32(size), BiHeight: -int32(size), BiPlanes: 1, BiBitCount: 32,
	}}
	bi.Header.BiSize = uint32(unsafe.Sizeof(bi.Header))
	var bits unsafe.Pointer
	hbm, _, _ := pCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbm == 0 || bits == nil {
		return 0
	}
	copy(unsafe.Slice((*uint32)(bits), size*size), px)
	return hbm
}

func iconSize() int {
	if s, _, _ := pGetSystemMetrics.Call(SM_CXSMICON); s >= 16 && s <= 64 {
		return int(s)
	}
	return 16
}

// makeIcon: desenho do periférico (estilo contorno) em cima e a porcentagem embaixo.
func makeIcon(level int, connected bool, kind string) uintptr {
	size := iconSize()
	text := "-"
	if level >= 0 && connected {
		text = strconv.Itoa(level)
	}
	fg := uint32(0xFFFFFF)
	if lightTaskbar() {
		fg = 0x000000
	}
	tc := fg
	if settings.Colored && level >= 0 && connected {
		tc = levelColor(level)
		if lightTaskbar() { // tons mais escuros para contrastar com a barra clara
			tc = map[uint32]uint32{0x4ADE80: 0x15803D, 0xFACC15: 0xA16207, 0xF87171: 0xB91C1C}[tc]
		}
	}
	px := renderIcon(iconOpts{Size: size, Kind: kind, Text: text, FG: fg, TextColor: tc,
		OnlyText: settings.OnlyNumber && level >= 0 && connected})
	hbmColor := makeDIB(px, size)
	if hbmColor == 0 {
		return 0
	}
	hbmMask, _, _ := pCreateBitmap.Call(uintptr(size), uintptr(size), 1, 1, 0)
	ii := ICONINFO{FIcon: 1, HbmMask: hbmMask, HbmColor: hbmColor}
	hIcon, _, _ := pCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	pDeleteObject.Call(hbmColor)
	pDeleteObject.Call(hbmMask)
	return hIcon
}

// menuBitmap: só o desenho, na cor do texto do menu.
func menuBitmap(kind string) uintptr {
	size := iconSize()
	c, _, _ := pGetSysColor.Call(COLOR_MENUTEXT)
	col := uint32(c) // COLORREF = 0x00BBGGRR
	rgb := (col&0xFF)<<16 | (col>>8&0xFF)<<8 | (col >> 16 & 0xFF)
	return makeDIB(renderIcon(iconOpts{Size: size, Kind: kind, FG: rgb}), size)
}
