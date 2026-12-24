//go:build windows

package main

import (
	"fmt"
	"unsafe"
)

// Controles Xbox (adaptador sem fio, Bluetooth ou cabo) e headsets ligados
// neles, pela API XInput do Windows. O Windows só informa 4 níveis
// (vazio/baixo/médio/cheio), por isso a % é aproximada.

func scanXInput() []Device {
	if pXInputGetBatteryInfo.Find() != nil {
		return nil
	}
	levels := []int{5, 30, 65, 100}
	var out []Device
	for user := 0; user < 4; user++ {
		for devType, label := range []string{"Controle Xbox", "Headset do controle Xbox"} {
			var info [2]byte // BatteryType, BatteryLevel
			r, _, _ := pXInputGetBatteryInfo.Call(uintptr(user), uintptr(devType), uintptr(unsafe.Pointer(&info[0])))
			if r != 0 {
				continue
			}
			typ, lvl := info[0], int(info[1])
			if typ == 0x00 || typ == 0x01 { // desconectado / com fio (sem bateria)
				continue
			}
			if lvl > 3 {
				lvl = 3
			}
			kind := "Gamepad"
			if devType == 1 {
				kind = "Headset"
			}
			out = append(out, Device{
				Key: fmt.Sprintf("xinput:%d:%d", user, devType), Name: fmt.Sprintf("%s %d", label, user+1),
				Kind: kind, Source: "XInput", Level: levels[lvl], Approx: true, Connected: true,
			})
		}
	}
	return out
}
