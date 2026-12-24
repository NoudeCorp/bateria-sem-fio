//go:build windows

package main

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// Integração com o Logitech G HUB: se ele estiver aberto, expõe a bateria
// dos dispositivos num WebSocket local (ws://localhost:9010). Serve de
// reforço para modelos que o HID++ direto não cobre.

type wsConn struct {
	c net.Conn
	r *bufio.Reader
}

func wsDial(addr string, timeout time.Duration) (*wsConn, error) {
	c, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return nil, err
	}
	key := make([]byte, 16)
	rand.Read(key)
	req := "GET / HTTP/1.1\r\nHost: " + addr + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + base64.StdEncoding.EncodeToString(key) + "\r\n" +
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Protocol: json\r\nOrigin: file://\r\n" +
		"Pragma: no-cache\r\nCache-Control: no-cache\r\n\r\n"
	c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Write([]byte(req)); err != nil {
		c.Close()
		return nil, err
	}
	r := bufio.NewReader(c)
	status, err := r.ReadString('\n')
	if err != nil || !strings.Contains(status, "101") {
		c.Close()
		return nil, fmt.Errorf("handshake recusado: %q", strings.TrimSpace(status))
	}
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			c.Close()
			return nil, err
		}
		if line == "\r\n" {
			break
		}
	}
	return &wsConn{c: c, r: r}, nil
}

func (w *wsConn) send(text string) error {
	p := []byte(text)
	hdr := []byte{0x81}
	switch {
	case len(p) < 126:
		hdr = append(hdr, 0x80|byte(len(p)))
	case len(p) < 65536:
		hdr = append(hdr, 0x80|126, byte(len(p)>>8), byte(len(p)))
	default:
		hdr = append(hdr, 0x80|127)
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(len(p)))
		hdr = append(hdr, b[:]...)
	}
	mask := make([]byte, 4)
	rand.Read(mask)
	hdr = append(hdr, mask...)
	for i := range p {
		p[i] ^= mask[i%4]
	}
	_, err := w.c.Write(append(hdr, p...))
	return err
}

func (w *wsConn) recv() (string, error) {
	var msg []byte
	for {
		h := make([]byte, 2)
		if _, err := io.ReadFull(w.r, h); err != nil {
			return "", err
		}
		op := h[0] & 0x0F
		n := uint64(h[1] & 0x7F)
		if n == 126 {
			b := make([]byte, 2)
			io.ReadFull(w.r, b)
			n = uint64(binary.BigEndian.Uint16(b))
		} else if n == 127 {
			b := make([]byte, 8)
			io.ReadFull(w.r, b)
			n = binary.BigEndian.Uint64(b)
		}
		var mask []byte
		if h[1]&0x80 != 0 {
			mask = make([]byte, 4)
			io.ReadFull(w.r, mask)
		}
		if n > 8<<20 {
			return "", errors.New("mensagem grande demais")
		}
		p := make([]byte, n)
		if _, err := io.ReadFull(w.r, p); err != nil {
			return "", err
		}
		if mask != nil {
			for i := range p {
				p[i] ^= mask[i%4]
			}
		}
		switch op {
		case 0x8:
			return "", io.EOF
		case 0x9: // ping → pong
			w.c.Write(append([]byte{0x8A, 0x80 | byte(len(p))}, append([]byte{0, 0, 0, 0}, p...)...))
			continue
		case 0xA:
			continue
		}
		msg = append(msg, p...)
		if h[0]&0x80 != 0 {
			return string(msg), nil
		}
	}
}

type ghubMsg struct {
	Path    string          `json:"path"`
	Payload json.RawMessage `json:"payload"`
}

func scanGHub() []Device {
	ws, err := wsDial("127.0.0.1:9010", 300*time.Millisecond)
	if err != nil {
		return nil // G HUB não está aberto
	}
	defer ws.c.Close()
	ws.c.SetDeadline(time.Now().Add(4 * time.Second))
	ws.send(`{"msgId":"","verb":"GET","path":"/devices/list"}`)

	type info struct {
		ID           string `json:"id"`
		Name         string `json:"extendedDisplayName"`
		DisplayName  string `json:"displayName"`
		DeviceType   string `json:"deviceType"`
		Capabilities struct {
			HasBattery bool `json:"hasBatteryStatus"`
		} `json:"capabilities"`
	}
	devs := map[string]*Device{}
	pending := 0
	for {
		text, err := ws.recv()
		if err != nil {
			break
		}
		var m ghubMsg
		if json.Unmarshal([]byte(text), &m) != nil {
			continue
		}
		switch {
		case m.Path == "/devices/list":
			var p struct {
				DeviceInfos []info `json:"deviceInfos"`
			}
			json.Unmarshal(m.Payload, &p)
			for _, d := range p.DeviceInfos {
				if !d.Capabilities.HasBattery {
					continue
				}
				name := d.Name
				if name == "" {
					name = d.DisplayName
				}
				kind := map[string]string{"mouse": "Mouse", "keyboard": "Teclado", "headset": "Headset"}[strings.ToLower(d.DeviceType)]
				devs[d.ID] = &Device{Key: "ghub:" + d.ID, Name: name, Kind: kind, Source: "Logitech G HUB", Level: -1, Connected: true}
				ws.send(`{"msgId":"","verb":"GET","path":"/battery/` + d.ID + `/state"}`)
				pending++
			}
			if pending == 0 {
				return nil
			}
		case strings.HasPrefix(m.Path, "/battery/") && strings.HasSuffix(m.Path, "/state"):
			var p struct {
				DeviceID   string  `json:"deviceId"`
				Percentage float64 `json:"percentage"`
				Charging   bool    `json:"charging"`
			}
			json.Unmarshal(m.Payload, &p)
			id := p.DeviceID
			if id == "" {
				id = strings.TrimSuffix(strings.TrimPrefix(m.Path, "/battery/"), "/state")
			}
			if d, ok := devs[id]; ok {
				d.Level, d.Charging = int(p.Percentage), p.Charging
			}
			pending--
		}
		if pending <= 0 && len(devs) > 0 {
			break
		}
	}
	var out []Device
	for _, d := range devs {
		if d.Level >= 0 {
			out = append(out, *d)
		}
	}
	return out
}
