#!/usr/bin/env python3
"""Join the pictures tests/browser/themes.py took into two sheets.

  theme-sheets.py <folder holding the themes folder> [folder for the sheets]

Writes themes-dark.png and themes-light.png: one row for each palette, its
name at the left, then the overview, a device, the patches and the account
page. Needs Pillow.
"""
import os
import sys

from PIL import Image, ImageDraw, ImageFont

source = os.path.join(sys.argv[1], "themes")
target = sys.argv[2] if len(sys.argv) > 2 else sys.argv[1]
pages = ("overview", "device", "patches", "account")
names = sorted({f.split("-")[0] for f in os.listdir(source) if f.endswith("-dark-overview.png")},
               key=lambda n: os.path.getmtime(os.path.join(source, n + "-dark-overview.png")))
W, H, PAD, SIDE, TOP = 560, 350, 12, 150, 76
font = ImageFont.load_default(size=22)
small = ImageFont.load_default(size=16)

for version in ("dark", "light"):
    ink, paper = ((235, 235, 235), (16, 16, 16)) if version == "dark" else ((20, 20, 20), (250, 250, 250))
    sheet = Image.new("RGB", (SIDE + len(pages) * (W + PAD) + PAD, TOP + len(names) * (H + PAD) + PAD), paper)
    draw = ImageDraw.Draw(sheet)
    draw.text((PAD, 10), "patchbreech themes, %s" % version, fill=ink, font=font)
    for column, name in enumerate(pages):
        draw.text((SIDE + column * (W + PAD) + PAD, 50), name, fill=ink, font=small)
    for row, palette in enumerate(names):
        y = TOP + row * (H + PAD)
        draw.text((PAD, y + H // 2 - 14), palette.capitalize(), fill=ink, font=font)
        for column, name in enumerate(pages):
            shot = Image.open(os.path.join(source, "%s-%s-%s.png" % (palette, version, name))).convert("RGB")
            sheet.paste(shot.resize((W, H), Image.LANCZOS), (SIDE + column * (W + PAD) + PAD, y))
    path = os.path.join(target, "themes-%s.png" % version)
    sheet.save(path)
    print(path)
