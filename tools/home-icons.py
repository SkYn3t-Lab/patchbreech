#!/usr/bin/env python3
"""Draws the icon of the home version for each thing it can be doing, at the
sizes a taskbar uses, as .ico files, and the program's own icon. Run from the
root of the repository, and tools/windows/details after it:

    python3 tools/home-icons.py [a picture of all of them, to look at]

The whole fox is the icon. What is going on is a mark at its lower right,
told apart by shape as well as by color, on a rim of the taskbar's opposite
so that it is seen on a light one and on a dark one. While something runs,
the thread goes around it, in frames.
"""
import sys

from PIL import Image, ImageDraw

HERE = "internal/home/web/"
SIZES = (16, 20, 24, 32, 48)
LARGE = 128  # in a notification, which does not show the thread
PROGRAM = "cmd/patchbreech/patchbreech.ico"
FRAMES = 8
UP = 8  # drawn this many times larger, and made smaller once
DARK, GOLD, ORANGE, RED, MOSS, GRAY, CREAM = "#15171a", "#ffc457", "#e8792a", "#d63a22", "#a9b57a", "#8b929a", "#f3e5c9"


def fox(size, gray=False):
    """The fox, cut out of its picture in a circle."""
    face = Image.open(HERE + "fox.webp").convert("RGBA")
    side = min(face.size)
    face = face.crop(((face.width - side) // 2, (face.height - side) // 2, (face.width + side) // 2, (face.height + side) // 2))
    face = face.resize((size, size), Image.LANCZOS)
    if gray:
        alpha = face.getchannel("A")
        face = Image.merge("RGBA", (*[face.convert("L").point(lambda v: 60 + v // 2)] * 3, alpha))
    mask = Image.new("L", (size, size), 0)
    ImageDraw.Draw(mask).ellipse((0, 0, size - 1, size - 1), fill=255)
    out = Image.new("RGBA", (size, size))
    out.paste(face, (0, 0), mask)
    return out


def icon(size, state, frame=0):
    n = size * UP
    img = Image.new("RGBA", (n, n))
    d = ImageDraw.Draw(img)
    runs = state == "work"
    edge = n * (0.13 if runs else 0.0)
    inner = round(n - 2 * edge)
    img.alpha_composite(fox(inner, state == "off"), (round(edge), round(edge)))
    if runs:
        wide = round(n * 0.11)
        d.arc((0, 0, n - 1, n - 1), 0, 360, fill="#6d757e", width=wide)
        start = -90 + frame * 360 / FRAMES
        d.arc((0, 0, n - 1, n - 1), start, start + 130, fill=GOLD, width=wide)
        return img.resize((size, size), Image.LANCZOS)
    if state == "calm":
        return img.resize((size, size), Image.LANCZOS)
    # the mark: r wide, in the lower right corner
    r = n * 0.29
    rim = n * 0.055
    x = y = n - r - rim * (1.3 if state == "critical" else 1)

    def shape(grow, fill):
        k = r + grow * (1.3 if state == "critical" else 1)
        if state == "critical":
            d.polygon([(x, y - k), (x + k, y + k * 0.8), (x - k, y + k * 0.8)], fill=fill)
        elif state == "security":
            d.polygon([(x, y - k), (x + k, y), (x, y + k), (x - k, y)], fill=fill)
        elif state == "off":
            d.rectangle((x - k * 0.8, y - k * 0.8, x + k * 0.8, y + k * 0.8), fill=fill)
        else:
            d.ellipse((x - k, y - k, x + k, y + k), fill=fill)

    shape(rim, DARK)
    shape(0, {"critical": RED, "security": ORANGE, "update": GOLD, "restart": MOSS, "off": GRAY}[state])
    w = max(1, round(n * 0.07))
    ink = "#ffffff" if state in ("critical", "off") else DARK
    if state in ("critical", "security"):
        d.line((x, y - r * 0.42, x, y + r * 0.12), fill=ink, width=w)
        d.ellipse((x - w / 2, y + r * 0.32, x + w / 2, y + r * 0.32 + w), fill=ink)
    elif state == "update":
        d.line((x, y - r * 0.5, x, y + r * 0.52), fill=ink, width=w)
        d.line((x - r * 0.45, y - r * 0.05, x, y - r * 0.52, x + r * 0.45, y - r * 0.05), fill=ink, width=w, joint="curve")
    elif state == "restart":
        k = r * 0.52
        d.arc((x - k, y - k, x + k, y + k), -50, 230, fill=ink, width=w)
        d.line((x, y - r * 0.75, x, y - r * 0.05), fill=ink, width=w)
    elif state == "off":
        k = r * 0.38
        d.line((x - k, y - k, x + k, y + k), fill=ink, width=w)
        d.line((x + k, y - k, x - k, y + k), fill=ink, width=w)
    return img.resize((size, size), Image.LANCZOS)


ALL = [("calm", 0), ("update", 0), ("security", 0), ("critical", 0), ("restart", 0), ("off", 0)] + [("work", f) for f in range(FRAMES)]


def save(name, sizes, state, frame=0):
    images = [icon(s, state, frame) for s in sizes]
    images[-1].save(name, sizes=[(s, s) for s in sizes], append_images=images[:-1])


def main():
    for state, frame in ALL:
        name = "icon-" + state + (str(frame) if state == "work" else "") + ".ico"
        save(HERE + name, SIZES if state == "work" else (*SIZES, LARGE), state, frame)
    save(PROGRAM, (16, 20, 24, 32, 40, 48, 64, 256), "calm")
    fox(256).save("internal/window/patchbreech.png", optimize=True)  # the applications menu of a desktop
    if len(sys.argv) > 1:
        zoom, gap = 4, 12
        rows = []
        for back in ("#1f1f1f", "#eeeeee"):
            for size in (16, 24, 32):
                row = Image.new("RGBA", (len(ALL) * (32 * zoom + gap) + gap, size * zoom + 2 * gap), back)
                for i, (state, frame) in enumerate(ALL):
                    one = icon(size, state, frame)
                    row.alpha_composite(one.resize((size * zoom, size * zoom), Image.NEAREST), (gap + i * (32 * zoom + gap), gap))
                rows.append(row)
        sheet = Image.new("RGBA", (rows[0].width, sum(r.height for r in rows)))
        at = 0
        for r in rows:
            sheet.paste(r, (0, at))
            at += r.height
        sheet.save(sys.argv[1])


main()
