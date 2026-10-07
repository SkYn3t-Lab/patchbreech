"""Build the portal's small images from the brand art.

Usage: mkassets.py <assets dir> <output dir>
"""
import sys
from PIL import Image

src, out = sys.argv[1], sys.argv[2]

icon = Image.open(src + "/icon.png").convert("RGB")
icon.resize((192, 192), Image.LANCZOS).save(out + "/icon.png", optimize=True)

banner = Image.open(src + "/banner.png").convert("RGB")
banner.save(out + "/banner.jpg", quality=84, optimize=True, progressive=True)

# The wordmark is the title lettering lifted off the parchment: how dark a
# pixel is becomes how opaque it is, so it can be laid on any background.
x0, x1 = 90, 610
grey = banner.crop((x0, 0, x1, banner.height)).convert("L")
px = grey.load()
rows = [y for y in range(grey.height) if sum(1 for x in range(grey.width) if px[x, y] < 90) > 110]
# The lettering is the tallest run of consecutive dark rows near the middle.
runs, start = [], None
for y in range(grey.height + 1):
    dark = y in rows
    if dark and start is None:
        start = y
    if not dark and start is not None:
        runs.append((start, y))
        start = None
top, bottom = max(runs, key=lambda r: r[1] - r[0])
cols = [x for x in range(grey.width) if any(px[x, y] < 90 for y in range(top, bottom))]
left, right = min(cols), max(cols) + 1
crop = grey.crop((left, top, right, bottom))
lo, hi = 70, 170  # at or below lo is solid ink, at or above hi is bare paper
alpha = crop.point(lambda v: 255 if v <= lo else 0 if v >= hi else int(255 * (hi - v) / (hi - lo)))
for name, colour in (("wordmark-dark.png", (239, 227, 200)), ("wordmark-light.png", (46, 34, 24))):
    img = Image.new("RGBA", crop.size, colour + (0,))
    img.putalpha(alpha)
    img.save(out + "/" + name, optimize=True)
    a = img.getchannel("A")
    hist = a.histogram()
    print(name, img.size, img.mode, "opaque=%d clear=%d" % (sum(hist[200:]), hist[0]), "bbox", a.getbbox())
