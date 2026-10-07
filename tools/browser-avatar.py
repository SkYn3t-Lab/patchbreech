#!/usr/bin/env python3
"""Check the picture on the account page in a real browser.

  browser-avatar.py <portal address> <folder for pictures of the page>

Signs in to a portal started by tools/demo.sh as morgan, chooses a picture
whose left half is red and right half blue, and checks what a person would
see: the picture appears at once, it can be zoomed and dragged, saving
shows it on the page, the saved picture is what was inside the circle, a
file that is no picture is refused in words, and the picture can be
removed. Needs Playwright. tools/browser-test.sh runs it.
"""
import struct
import sys
import zlib

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
fails = 0


def check(what, got, want):
    global fails
    if got == want:
        print("  ok    " + what)
    else:
        fails += 1
        print("  FAIL  %s: got %r, want %r" % (what, got, want))


def two_halves():
    """A wide PNG, 800 by 400: red on the left, blue on the right."""
    row = b"\x00" + bytes((220, 30, 30)) * 400 + bytes((30, 30, 220)) * 400

    def chunk(kind, body):
        return struct.pack(">I", len(body)) + kind + body + struct.pack(">I", zlib.crc32(kind + body))

    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", 800, 400, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(row * 400)) + chunk(b"IEND", b""))


def saved(page):
    """The picture the portal now serves for morgan: its width, its height
    and the colour at its middle, read by the browser itself."""
    return page.evaluate("""async () => {
        const src = document.querySelector('img.avatar').getAttribute('src');
        const bitmap = await createImageBitmap(await (await fetch(src, {cache: 'no-store'})).blob());
        const c = document.createElement('canvas');
        c.width = bitmap.width; c.height = bitmap.height;
        const d = c.getContext('2d');
        d.drawImage(bitmap, 0, 0);
        return [bitmap.width, bitmap.height, Array.from(d.getImageData(bitmap.width >> 1, bitmap.height >> 1, 1, 1).data)];
    }""")


def reddish(pixel):
    return pixel[0] > 150 and pixel[2] < 100


def bluish(pixel):
    return pixel[2] > 150 and pixel[0] < 100


with sync_playwright() as p:
    browser = p.chromium.launch()
    page = browser.new_context(viewport={"width": 1200, "height": 1000}).new_page()
    faults = []
    page.on("console", lambda m: faults.append(m.text) if m.type == "error" else None)
    page.on("pageerror", lambda e: faults.append(str(e)))
    page.goto(url + "/login")
    page.fill("#name", "morgan")
    page.fill("#token", "demo-password-123")
    page.click("button.primary")
    page.goto(url + "/account")

    print("1. choosing a picture shows it")
    check("nothing to place before a file is chosen", page.is_visible("#crop"), False)
    check("morgan starts with initials", page.locator("img.avatar").count(), 0)
    page.set_input_files("#picture", {"name": "halves.png", "mimeType": "image/png", "buffer": two_halves()})
    page.wait_for_selector("#crop:not([hidden])", timeout=5000)
    check("the picture appears without pressing anything", page.is_visible("#cropview"), True)
    check("the plain button gives way to Save", (page.is_visible("#pictureform button"), page.is_visible("#cropsave")), (False, True))
    middle = page.evaluate("() => { const c = document.getElementById('cropview'); const d = c.getContext('2d'); "
                           "return [Array.from(d.getImageData(120, 240, 1, 1).data), Array.from(d.getImageData(360, 240, 1, 1).data)]; }")
    check("it starts on the middle: red on the left, blue on the right", (reddish(middle[0]), bluish(middle[1])), (True, True))
    page.screenshot(path=out + "/avatar-chosen.png")

    print("2. placing it")
    box = page.locator("#cropview").bounding_box()
    cx, cy = box["x"] + box["width"] / 2, box["y"] + box["height"] / 2
    page.mouse.move(cx, cy)
    page.mouse.down()
    page.mouse.move(cx + 400, cy, steps=8)
    page.mouse.up()
    dragged = page.evaluate("() => { const d = document.getElementById('cropview').getContext('2d'); "
                            "return [Array.from(d.getImageData(120, 240, 1, 1).data), Array.from(d.getImageData(360, 240, 1, 1).data)]; }")
    check("dragged right as far as it goes, the square shows only the red half", (reddish(dragged[0]), reddish(dragged[1])), (True, True))
    page.evaluate("() => { const z = document.getElementById('cropzoom'); z.value = 200; z.dispatchEvent(new Event('input')); }")
    zoomed = page.evaluate("() => { const d = document.getElementById('cropview').getContext('2d'); return Array.from(d.getImageData(240, 240, 1, 1).data); }")
    check("zoomed in, it is still red and still fills the square", reddish(zoomed), True)
    page.focus("#cropview")
    for _ in range(80):
        page.keyboard.press("ArrowLeft")
    keyed = page.evaluate("() => { const d = document.getElementById('cropview').getContext('2d'); return Array.from(d.getImageData(240, 240, 1, 1).data); }")
    check("the arrow keys move it too: the blue half comes into the middle", bluish(keyed), True)
    page.screenshot(path=out + "/avatar-placed.png")

    print("3. saving updates the page")
    page.click("#cropsave")
    page.wait_for_url("**/account?saved=picture", timeout=8000)
    check("the page shows a picture where the initials were", page.locator("img.avatar").count() > 0, True)
    kept = saved(page)
    check("the saved picture is square", kept[0], kept[1])
    check("and is what was inside the circle: blue in the middle", bluish(kept[2]), True)
    check("the page says it was saved", page.locator(".flash").count() > 0, True)
    page.screenshot(path=out + "/avatar-saved.png")

    print("4. choosing again, and a file that is no picture")
    page.set_input_files("#picture", {"name": "halves.png", "mimeType": "image/png", "buffer": two_halves()})
    page.wait_for_selector("#crop:not([hidden])", timeout=5000)
    page.click("#cropcancel")
    check("Choose another puts the page back", (page.is_visible("#crop"), page.is_visible("#pictureform button")), (False, True))
    page.set_input_files("#picture", {"name": "notes.png", "mimeType": "image/png", "buffer": b"this is not a picture"})
    page.wait_for_selector("#cropsaid:not([hidden])", timeout=5000)
    check("a file that is no picture is refused in words", "could not be read as a picture" in page.inner_text("#cropsaid"), True)
    check("and the picture saved before is untouched", bluish(saved(page)[2]), True)

    print("5. removing it")
    page.goto(url + "/account")
    page.click("text=Remove the picture and show my initials")
    page.wait_for_url("**/account?saved=picture", timeout=8000)
    check("the initials are back", page.locator("img.avatar").count(), 0)
    check("the browser reported no fault", faults, [])
    browser.close()

print()
print("all passed" if fails == 0 else "%d failed" % fails)
sys.exit(1 if fails else 0)
