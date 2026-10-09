#!/usr/bin/env python3
"""Check the colour themes in a real browser, and photograph every one.

  browser-themes.py <portal address> <folder for pictures of the pages>

Signs in to a portal started by tools/demo.sh as morgan and, for each of
the ten palettes in its dark and its light version, chooses it on the
account page the way a person would, then opens the overview, a device,
the patches and the account page and checks that what the browser drew is
that palette: the page's background, its words, the sidebar, a link and the
filled button, each compared with the colour the stylesheet names for it.
It also checks the choosing itself: by keyboard, on a phone's width, with
scripts turned off, and "the same as this device" on a device set to light.

The pictures go into <folder>/themes, named <palette>-<dark or light>-<page>.png;
tools/theme-sheets.py joins them into two sheets. Needs Playwright.
tools/browser-test.sh runs it.
"""
import os
import re
import sys
import urllib.request

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
shots = os.path.join(out, "themes")
os.makedirs(shots, exist_ok=True)
fails = 0


def check(what, got, want):
    global fails
    if got == want:
        print("  ok    " + what)
    else:
        fails += 1
        print("  FAIL  %s: got %r, want %r" % (what, got, want))


def palettes_of(css):
    """Every palette's colours as the stylesheet states them: palette, then
    "d" or "l", then the name. Read with no help from the browser."""
    found = {}
    for selectors, body in re.findall(r"([^{}]+)\{([^{}]*)\}", css):
        for selector in selectors.split(","):
            m = re.fullmatch(r'\[data-palette="([a-z]+)"\]', selector.strip())
            if m:
                sets = {"d": {}, "l": {}}
                for name, value in re.findall(r"--([dl]-[a-z-]+):\s*([^;]+);", body):
                    sets[name[0]][name[2:]] = value.strip()
                found[m.group(1)] = sets
    return found


def rgb(colour):
    """#rrggbb as the browser reports a colour."""
    return "rgb(%d, %d, %d)" % tuple(int(colour[i:i + 2], 16) for i in (1, 3, 5))


SEEN = """() => {
    const of = (selector, what) => { const e = document.querySelector(selector); return e ? getComputedStyle(e)[what] : 'nothing matches ' + selector; };
    return {
        palette: document.documentElement.dataset.palette,
        canvas: of('html', 'backgroundColor'), text: of('html', 'color'), surface: of('.side', 'backgroundColor'),
        link: of('main a:not(.button):not(.label):not(.chip):not(.tile):not(.tabs a)', 'color'),
        primary: of('button.primary, .button.primary', 'backgroundColor'),
        wide: document.documentElement.scrollWidth > window.innerWidth,
    };
}"""


def choose(page, palette, version):
    """Choose on the account page as a person does: click, click, save."""
    page.goto(url + "/account")
    page.check("input[name=palette][value=%s]" % palette)
    page.check("input[name=theme][value=%s]" % version)
    page.click("text=Save appearance")
    page.wait_for_url("**/account?saved=theme", timeout=8000)


stylesheet = urllib.request.urlopen(url + "/static/app.css").read().decode()
palettes = palettes_of(stylesheet)

with sync_playwright() as p:
    browser = p.chromium.launch()
    context = browser.new_context(viewport={"width": 1440, "height": 900}, device_scale_factor=1)
    page = context.new_page()
    faults = []
    page.on("console", lambda m: faults.append(m.text) if m.type == "error" else None)
    page.on("pageerror", lambda e: faults.append(str(e)))

    print("1. before anybody is signed in")
    page.goto(url + "/login")
    first = page.evaluate("document.documentElement.dataset.palette")
    check("there are ten palettes in the stylesheet", len(palettes), 10)
    check("the sign-in page is drawn in the first of them", page.evaluate("getComputedStyle(document.documentElement).backgroundColor"), rgb(palettes[first]["d"]["canvas"]))
    page.fill("#name", "morgan")
    page.fill("#token", "demo-password-123")
    page.click("button.primary")
    page.wait_for_url(url + "/")
    device = page.get_attribute("a[href^='/devices/']:has-text('web-01')", "href")
    page.goto(url + "/account")
    offered = page.eval_on_selector_all("input[name=palette]", "all => all.map(e => e.value)")
    check("the account page offers each of them", sorted(offered), sorted(palettes))
    check("and marks the one the page is drawn in", page.evaluate("document.querySelector('input[name=palette]:checked').value"), page.evaluate("document.documentElement.dataset.palette"))

    print("2. every palette, dark and light, on four pages")
    for palette in offered:
        for version, letter in (("dark", "d"), ("light", "l")):
            choose(page, palette, version)
            want = palettes[palette][letter]
            wrong = []
            for name, path in (("overview", "/overview"), ("device", device), ("patches", "/patches?tick=routine"), ("account", "/account")):
                page.goto(url + path)
                seen = page.evaluate(SEEN)
                if seen["palette"] != palette:
                    wrong.append("%s says it is %s" % (name, seen["palette"]))
                for part in ("canvas", "text", "surface", "link", "primary"):
                    if part == "primary" and name == "overview":
                        continue  # the overview has no filled button
                    if seen[part] != rgb(want[part]):
                        wrong.append("%s: %s is %s, and the stylesheet says %s" % (name, part, seen[part], rgb(want[part])))
                if seen["wide"]:
                    wrong.append(name + " is wider than the window")
                page.screenshot(path="%s/%s-%s-%s.png" % (shots, palette, version, name))
            check("%s %s: background, words, sidebar, link and button on four pages" % (palette, version), wrong, [])
            mark = page.evaluate("[...document.querySelectorAll('.wordmark')].filter(e => getComputedStyle(e).display != 'none').map(e => e.getAttribute('src'))")
            check("%s %s: the wordmark for a %s page" % (palette, version, version), mark, ["/static/wordmark-%s.png" % version])

    print("3. the same as this device")
    choose(page, "fern", "system")
    for scheme, letter in (("light", "l"), ("dark", "d")):
        page.emulate_media(color_scheme=scheme)
        page.goto(url + "/overview")
        check("on a device set to %s the page is fern's %s version" % (scheme, scheme), page.evaluate(SEEN)["canvas"], rgb(palettes["fern"][letter]["canvas"]))
    page.emulate_media(color_scheme=None)

    print("4. by keyboard")
    page.goto(url + "/account")
    page.focus("input[name=palette]:checked")
    page.keyboard.press("ArrowRight")
    after = offered[(offered.index("fern") + 1) % len(offered)]
    check("the arrow key moves to the next palette", page.evaluate("document.querySelector('input[name=palette]:checked').value"), after)
    ring = page.evaluate("(() => { const e = document.activeElement; const s = getComputedStyle(e); return [e.name, s.outlineStyle, parseFloat(s.outlineWidth) >= 2]; })()")
    check("what has the keyboard is ringed", ring, ["palette", "solid", True])
    page.keyboard.press("Enter")
    page.wait_for_url("**/account?saved=theme", timeout=8000)
    check("Enter saves it", page.evaluate("document.documentElement.dataset.palette"), after)
    check("the page says it was saved", page.locator(".flash.ok").count(), 1)

    print("5. on a phone's width")
    phone = browser.new_context(viewport={"width": 390, "height": 844}, device_scale_factor=1, has_touch=True, storage_state=context.storage_state()).new_page()
    phone.goto(url + "/account")
    check("the account page fits", phone.evaluate("document.documentElement.scrollWidth > window.innerWidth"), False)
    boxes = phone.eval_on_selector_all(".swatch", "all => all.map(e => { const r = e.getBoundingClientRect(); return [r.left >= 0, r.right <= window.innerWidth, r.width >= 100, r.height >= 44]; })")
    check("all ten swatches are on the page, whole and large enough to touch", boxes, [[True, True, True, True]] * 10)
    phone.tap("label.swatch[data-palette=ink]")
    phone.click("text=Save appearance")
    phone.wait_for_url("**/account?saved=theme", timeout=8000)
    check("touching a swatch and saving chooses it", phone.evaluate("document.documentElement.dataset.palette"), "ink")
    phone.locator("fieldset.palettes").scroll_into_view_if_needed()
    phone.screenshot(path=shots + "/phone-account.png")

    print("6. with scripts turned off")
    plain = browser.new_context(viewport={"width": 1200, "height": 900}, java_script_enabled=False, storage_state=context.storage_state()).new_page()
    plain.goto(url + "/account")
    plain.check("input[name=palette][value=maple]")
    plain.check("input[name=theme][value=light]")
    plain.click("text=Save appearance")
    plain.wait_for_url("**/account?saved=theme", timeout=8000)
    tag = re.search(r"<html[^>]*>", plain.content()).group(0)
    check("the page the server sends already names the palette and the version", ('data-palette="maple"' in tag, 'data-theme="light"' in tag), (True, True))
    plain.goto(url + "/overview")
    check("and is drawn in them with no script run", plain.locator("html").evaluate("e => getComputedStyle(e).backgroundColor"), rgb(palettes["maple"]["l"]["canvas"]))

    print("7. each swatch shows its own palette, whichever the page is in")
    page.goto(url + "/account")
    halves = page.eval_on_selector_all(".swatch", "all => all.map(e => [e.dataset.palette, getComputedStyle(e.querySelector('.half.dark')).backgroundColor, getComputedStyle(e.querySelector('.half.light')).backgroundColor, getComputedStyle(e.querySelector('.half.dark i')).backgroundColor])")
    check("dark half, light half and accent of all ten", halves, [[k, rgb(palettes[k]["d"]["canvas"]), rgb(palettes[k]["l"]["canvas"]), rgb(palettes[k]["d"]["primary"])] for k in offered])

    # Leave morgan as the demo made them, for whatever runs next.
    choose(page, first, "dark")
    check("the browser reported no fault", faults, [])
    browser.close()

print()
print("all passed" if fails == 0 else "%d failed" % fails)
sys.exit(1 if fails else 0)
