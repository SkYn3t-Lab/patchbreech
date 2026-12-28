#!/usr/bin/env python3
"""Check the Held page in a real browser.

  held.py <portal address> <folder for pictures of the pages>

Against a portal started by tools/demo.sh: morgan, an administrator, opens
the page from the menu, holds a name on every device and another on one
device, sees how many devices each holds something back on, finds the update
on a device with no box to choose it by, is told what is wrong with a hold
that cannot be, and deletes both. sam, a viewer, sees the holds and no form
or button. The page is also read at a phone's width, a hold is made and
deleted with scripts turned off, and the words of the page are measured
against their backgrounds in each of the ten palettes, dark and light. What
was held is held no longer at the end.

The pictures go into <folder>/held. Needs Playwright.
tests/browser/run.sh runs it.
"""
import os
import sys

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
shots = os.path.join(out, "held")
os.makedirs(shots, exist_ok=True)
fails = 0


def check(what, got, want):
    global fails
    if got == want:
        print("  ok    " + what)
    else:
        fails += 1
        print("  FAIL  %s: got %r, want %r" % (what, got, want))


def sign_in(context, name):
    page = context.new_page()
    page.goto(url + "/login")
    page.fill("#name", name)
    page.fill("#token", "demo-password-123")
    page.click("button.primary")
    page.wait_for_url(url + "/")
    return page


def said(text):
    return " ".join(text.split())


def rows(page):
    """The holds on the page: the name, where, and what it holds back now."""
    return [[said(cell) for cell in row] for row in page.eval_on_selector_all(
        "table.list tbody tr", "all => all.map(r => ['td.name .mono', 'td[data-label=\"Held on\"]', 'td[data-label=\"Holds back now\"]'].map(s => r.querySelector(s).textContent))")]


def hold(page, name, device="", why=""):
    page.fill("#pattern", name)
    if device:
        page.select_option("#device", label=device)
    page.fill("#why", why)
    page.click("aside button.primary")


def overflows(page):
    return page.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth")


# The least contrast between the words of the page and what they stand on,
# for each kind of thing on it, with see-through backgrounds laid over what
# is under them.
CONTRAST = """(kinds) => {
    const parse = c => {
        const m = c.match(/^rgba?\\(([^)]+)\\)$/);
        if (!m) return null;
        const p = m[1].split(',').map(parseFloat);
        return {r: p[0], g: p[1], b: p[2], a: p.length > 3 ? p[3] : 1};
    };
    const over = (top, under) => ({r: top.r * top.a + under.r * (1 - top.a), g: top.g * top.a + under.g * (1 - top.a), b: top.b * top.a + under.b * (1 - top.a), a: 1});
    const ground = e => {
        const stack = [];
        for (let n = e; n; n = n.parentElement) {
            const c = parse(getComputedStyle(n).backgroundColor);
            if (!c) return null;
            stack.push(c);
            if (c.a === 1) break;
        }
        let g = {r: 255, g: 255, b: 255, a: 1};
        for (let i = stack.length - 1; i >= 0; i--) g = over(stack[i], g);
        return g;
    };
    const light = c => {
        const f = v => { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); };
        return 0.2126 * f(c.r) + 0.7152 * f(c.g) + 0.0722 * f(c.b);
    };
    const found = {};
    for (const kind of kinds) {
        let least = null;
        for (const e of document.querySelectorAll(kind)) {
            if (e.offsetParent === null) continue;
            const under = ground(e), words = parse(getComputedStyle(e).color);
            if (!under || !words) { least = -1; break; }
            const a = light(over(words, under)), b = light(under);
            const ratio = (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
            if (least === null || ratio < least) least = ratio;
        }
        found[kind] = least;
    }
    return found;
}"""

KINDS = ["h1", ".sub", ".hint", "table.list th", "table.list td .mono", "table.list td .meta", "table.list td .label.warn",
         "table.list td button", "aside label", "aside input", "aside select", "aside button.primary"]

CURL = ["curl", "every device", "on 2 devices"]
OPENSSL = ["openssl*", "db-01", "on 1 device"]

with sync_playwright() as p:
    browser = p.chromium.launch()
    faults = []

    def watched(page):
        page.on("console", lambda m: faults.append(m.text) if m.type == "error" and "400" not in m.text else None)
        page.on("pageerror", lambda e: faults.append(str(e)))
        return page

    print("1. an administrator opens the page from the menu, and nothing is held")
    desk = browser.new_context(viewport={"width": 1440, "height": 900})
    page = watched(sign_in(desk, "morgan"))
    page.click("nav.menu a:has-text('Patches')")
    page.click("nav.tabs a:has-text('Held')")
    page.wait_for_url(url + "/held")
    check("the page says so", said(page.text_content("p.body.meta")), "Nothing is held.")

    print("2. a name is held on every device, and another on one")
    hold(page, "curl", why="waiting for the new proxy")
    check("it is listed, with the devices it holds something back on", rows(page), [CURL])
    hold(page, "openssl*", device="db-01")
    check("so is the second", sorted(rows(page)), sorted([CURL, OPENSSL]))
    check("the reason is under the name", page.locator("table.list td.name .meta").all_text_contents(), ["waiting for the new proxy"])
    page.screenshot(path=shots + "/held.png", full_page=True)

    print("3. the update cannot be chosen on a device it is held on")
    page.goto(url + "/")
    page.click("a[href^='/devices/']:has-text('web-01')")
    check("curl has no box", page.locator("input[name=item][aria-label='Choose curl']").count(), 0)
    check("openssl, held on another device, has one", page.locator("input[name=item][aria-label='Choose openssl']").count(), 1)
    check("and the page says curl is held", page.locator("tr:has-text('held on this portal')").count(), 1)
    page.screenshot(path=shots + "/device.png", full_page=True)

    print("4. a hold that cannot be is refused, and says why")
    page.goto(url + "/held")
    hold(page, "curl")
    check("the same one again: a message", page.locator("p.flash.danger").count(), 1)
    check("and nothing is added", len(rows(page)), 2)
    check("what was typed is still there", page.input_value("#pattern"), "curl")

    print("5. a viewer sees the holds and cannot change them")
    other = browser.new_context(viewport={"width": 1440, "height": 900})
    viewer = watched(sign_in(other, "sam"))
    viewer.goto(url + "/held")
    check("both are there", sorted(rows(viewer)), sorted([CURL, OPENSSL]))
    check("with no form and no button to delete", viewer.locator("form[action^='/settings/held']").count(), 0)

    print("6. at a phone's width")
    narrow = browser.new_context(viewport={"width": 390, "height": 844}, device_scale_factor=2)
    phone = watched(sign_in(narrow, "morgan"))
    phone.goto(url + "/held")
    check("both are there", len(rows(phone)), 2)
    check("the page is no wider than the phone", overflows(phone), False)
    check("no words run out of their place", phone.eval_on_selector_all(
        "table.list td", "all => all.filter(c => c.scrollWidth > c.clientWidth + 1).map(c => c.textContent.trim().slice(0, 40))"), [])
    phone.screenshot(path=shots + "/held-phone.png", full_page=True)

    print("7. the words of the page in every palette, dark and light")
    still = browser.new_context(viewport={"width": 1440, "height": 900}, reduced_motion="reduce")
    seen = watched(sign_in(still, "morgan"))
    seen.goto(url + "/account")
    palettes = seen.eval_on_selector_all("input[name=palette]", "all => all.map(e => e.value)")
    check("there are ten palettes", len(palettes), 10)
    seen.goto(url + "/held")
    for palette in palettes:
        for version in ("dark", "light"):
            # Drawn as the account page would have it drawn, without changing the account.
            seen.evaluate("([palette, version]) => { const h = document.documentElement; h.dataset.palette = palette; if (version == 'light') h.dataset.theme = 'light'; else delete h.dataset.theme; }", [palette, version])
            found = seen.evaluate(CONTRAST, KINDS)
            weak = sorted("%s %s" % (k, "is not on the page" if v is None else "%.2f" % v) for k, v in found.items() if v is None or v < 4.5)
            check("%s %s: every kind of words on the page stands out at 4.5 to 1 or better" % (palette, version), weak, [])
    seen.screenshot(path=shots + "/held-light.png", full_page=True)

    print("8. with scripts turned off, and both are deleted")
    plain = browser.new_context(viewport={"width": 1440, "height": 900}, java_script_enabled=False)
    off = sign_in(plain, "morgan")
    off.goto(url + "/held")
    hold(off, "tzdata")
    check("a third is made", off.locator("table.list tbody tr").count(), 3)
    for left in (2, 1, 0):
        off.locator("table.list form[action$='/delete'] button").first.click()
        check("%d left" % left, off.locator("table.list tbody tr").count(), left)
    page.goto(url + "/")
    page.click("a[href^='/devices/']:has-text('web-01')")
    check("curl can be chosen again", page.locator("input[name=item][aria-label='Choose curl']").count(), 1)

    check("no page reported a fault of its own", faults, [])
    browser.close()

print()
print("all passed" if fails == 0 else "%d failed" % fails)
sys.exit(1 if fails else 0)
