//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	appName = "BateriaSemFio"
	regKey  = `Software\BateriaSemFio`
	runKey  = `Software\Microsoft\Windows\CurrentVersion\Run`
)

type Settings struct {
	PerDevice      bool // um ícone por dispositivo
	AlertThreshold int  // % para avisar
	IntervalSec    int
	Colored        bool // porcentagem colorida (verde/amarelo/vermelho)
	OnlyNumber     bool // ícone da bandeja só com a porcentagem
	TaskbarBar     bool // faixa com desenho + % direto na barra de tarefas
	BarOffset      int  // distância (px) da faixa até a borda direita da barra; -1 = automático
	BarScale       int  // tamanho da faixa em % (85, 100, 120, 140)
}

func regOpen(path string, write bool) (uintptr, bool) {
	var k uintptr
	if write {
		r, _, _ := pRegCreateKeyExW.Call(HKEY_CURRENT_USER, uintptr(unsafe.Pointer(u16(path))), 0, 0, 0,
			KEY_READ|KEY_WRITE, 0, uintptr(unsafe.Pointer(&k)), 0)
		return k, r == 0
	}
	r, _, _ := pRegOpenKeyExW.Call(HKEY_CURRENT_USER, uintptr(unsafe.Pointer(u16(path))), 0, KEY_READ, uintptr(unsafe.Pointer(&k)))
	return k, r == 0
}

func regGetDWORD(path, name string, def int) int {
	k, ok := regOpen(path, false)
	if !ok {
		return def
	}
	defer pRegCloseKey.Call(k)
	var v, typ uint32
	size := uint32(4)
	r, _, _ := pRegQueryValueExW.Call(k, uintptr(unsafe.Pointer(u16(name))), 0, uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&size)))
	if r != 0 || typ != REG_DWORD {
		return def
	}
	return int(int32(v)) // permite valores negativos (ex.: -1)
}

func regSetDWORD(path, name string, v int) {
	k, ok := regOpen(path, true)
	if !ok {
		return
	}
	defer pRegCloseKey.Call(k)
	d := uint32(v)
	pRegSetValueExW.Call(k, uintptr(unsafe.Pointer(u16(name))), 0, REG_DWORD, uintptr(unsafe.Pointer(&d)), 4)
}

func regGetString(path, name string) (string, bool) {
	k, ok := regOpen(path, false)
	if !ok {
		return "", false
	}
	defer pRegCloseKey.Call(k)
	buf := make([]uint16, 1024)
	var typ uint32
	size := uint32(len(buf) * 2)
	r, _, _ := pRegQueryValueExW.Call(k, uintptr(unsafe.Pointer(u16(name))), 0, uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r != 0 {
		return "", false
	}
	return syscall.UTF16ToString(buf), true
}

func loadSettings() Settings {
	return Settings{
		PerDevice:      regGetDWORD(regKey, "PerDevice", 1) != 0,
		AlertThreshold: regGetDWORD(regKey, "AlertThreshold", 20),
		IntervalSec:    regGetDWORD(regKey, "IntervalSec", 60),
		Colored:        regGetDWORD(regKey, "Colored", 0) != 0,
		OnlyNumber:     regGetDWORD(regKey, "OnlyNumber", 0) != 0,
		TaskbarBar:     regGetDWORD(regKey, "TaskbarBar", 1) != 0,
		BarOffset:      regGetDWORD(regKey, "BarOffset", -1),
		BarScale:       regGetDWORD(regKey, "BarScale", 100),
	}
}

func saveSettings(s Settings) {
	b := 0
	if s.PerDevice {
		b = 1
	}
	regSetDWORD(regKey, "PerDevice", b)
	regSetDWORD(regKey, "AlertThreshold", s.AlertThreshold)
	regSetDWORD(regKey, "IntervalSec", s.IntervalSec)
	c := 0
	if s.Colored {
		c = 1
	}
	regSetDWORD(regKey, "Colored", c)
	b2i := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	regSetDWORD(regKey, "OnlyNumber", b2i(s.OnlyNumber))
	regSetDWORD(regKey, "TaskbarBar", b2i(s.TaskbarBar))
	regSetDWORD(regKey, "BarOffset", s.BarOffset)
	regSetDWORD(regKey, "BarScale", s.BarScale)
}

func exePath() string {
	p, _ := os.Executable()
	return p
}

func autostartEnabled() bool {
	v, ok := regGetString(runKey, appName)
	return ok && v != ""
}

func setAutostart(on bool) {
	k, ok := regOpen(runKey, true)
	if !ok {
		return
	}
	defer pRegCloseKey.Call(k)
	if on {
		val, _ := syscall.UTF16FromString(`"` + exePath() + `"`)
		pRegSetValueExW.Call(k, uintptr(unsafe.Pointer(u16(appName))), 0, REG_SZ,
			uintptr(unsafe.Pointer(&val[0])), uintptr(len(val)*2))
	} else {
		pRegDeleteValueW.Call(k, uintptr(unsafe.Pointer(u16(appName))))
	}
}

// ---------- log ----------

var (
	logMu   sync.Mutex
	logFile *os.File
)

func logPath() string {
	dir := os.Getenv("APPDATA")
	if dir == "" {
		dir = os.TempDir()
	}
	dir = filepath.Join(dir, appName)
	os.MkdirAll(dir, 0o755)
	return filepath.Join(dir, "log.txt")
}

func initLog() {
	p := logPath()
	if fi, err := os.Stat(p); err == nil && fi.Size() > 512*1024 {
		os.Remove(p)
	}
	logFile, _ = os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
}

func logf(format string, a ...any) {
	logMu.Lock()
	defer logMu.Unlock()
	if logFile == nil {
		return
	}
	fmt.Fprintf(logFile, "%s  %s\r\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, a...))
}
