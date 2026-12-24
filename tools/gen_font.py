#!/usr/bin/env python3
"""Gera fontdata.bin: algarismos da fonte Inter (SIL OFL) pré-renderizados
com antisserrilhado para cada altura de 5 a 48 px.

Formato (little-endian):
  "BSF1"
  u8 número de alturas
  para cada altura:
    u8 altura h (altura do algarismo, em px)
    u8 número de caracteres
    para cada caractere:
      u8 caractere (ASCII)
      u8 largura w (avanço, em px)
      w*h bytes de cobertura 0..255 (linha a linha, de cima)

Uso: python3 tools/gen_font.py [Inter-Medium.otf] > fontdata.bin
"""
import struct
import sys

from PIL import Image, ImageDraw, ImageFont

CHARS = "0123456789-%~"
SS = 4  # supersampling
FONT = sys.argv[1] if len(sys.argv) > 1 else "/usr/share/fonts/opentype/inter/Inter-Medium.otf"


def render(h):
    # tamanho de fonte em que o "0" tem exatamente SS*h px de altura
    size = SS * h * 1.37
    for _ in range(12):
        f = ImageFont.truetype(FONT, round(size))
        b = f.getbbox("0", anchor="ls")
        cap = b[3] - b[1]
        size *= SS * h / cap
    f = ImageFont.truetype(FONT, round(size))
    top = f.getbbox("0", anchor="ls")[1]  # negativo: acima da linha de base
    out = []
    for ch in CHARS:
        adv = f.getlength(ch)
        w = max(1, round(adv / SS * 0.94))  # leve aperto entre algarismos
        W = w * SS
        img = Image.new("L", (W, SS * h), 0)
        d = ImageDraw.Draw(img)
        x = (W - adv) / 2
        d.text((x, -top), ch, font=f, fill=255, anchor="ls")
        small = img.resize((w, h), Image.BOX)
        out.append((ch, w, small.tobytes()))
    return out


def main():
    heights = list(range(5, 49))
    buf = bytearray(b"BSF1")
    buf.append(len(heights))
    for h in heights:
        glyphs = render(h)
        buf += struct.pack("BB", h, len(glyphs))
        for ch, w, data in glyphs:
            buf += struct.pack("BB", ord(ch), w)
            buf += data
    sys.stdout.buffer.write(bytes(buf))


if __name__ == "__main__":
    main()
