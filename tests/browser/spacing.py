#!/usr/bin/env python3
"""Check in a real browser that no page's words touch the box below them.

  spacing.py <portal address> <folder for pictures of the pages>

Against a portal started by tools/demo.sh: morgan, an administrator, opens
every page the menu and its tabs lead to, a device, a job, a policy and the
form for a job, at a desktop's width and a phone's. On each, what is drawn
right above a box has to end some way before it, and the name of the chosen
entry of a list has to fit in it. Nothing in a box may be cut off at its edge.

The pictures of the pages that fail go into <folder>/spacing. Needs
Playwright. tests/browser/run.sh runs it.
"""
import os
import sys

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
shots = os.path.join(out, "spacing")
os.makedirs(shots, exist_ok=True)
LEAST = 8  # pixels
fails = 0

# What stands less than the least distance above a box, a row of columns or a
# notice, and which lists cut off the entry chosen in them.
LOOK = """(least) => {
    const bad = [], drawn = e => e && e.getClientRects().length > 0 && e.checkVisibility();
    for (const box of document.querySelectorAll('.page > *, .page > form > *, .stack > *, .columns > *')) {
        if (!box.matches('.box, .columns, .stack, .flash') || !drawn(box)) continue;
        let above = box.previousElementSibling;
        while (above && (!drawn(above) || above.matches('.unseen'))) above = above.previousElementSibling;
        if (!above) continue;
        const a = above.getBoundingClientRect(), b = box.getBoundingClientRect();
        if (b.top < a.bottom - 1 && b.left > a.left) continue;  // beside it, not below
        if (b.top - a.bottom < least) bad.push(`${Math.round(b.top - a.bottom)}px between .${above.className || above.tagName} and .${box.className}`);
    }
    for (const box of document.querySelectorAll(".box:not(.scroll)")) {
        if (drawn(box) && box.scrollWidth > box.clientWidth + 1) {
            const edge = box.getBoundingClientRect().right, out = [...box.querySelectorAll("*")].filter(e => drawn(e) && e.getBoundingClientRect().right > edge + 1).pop();
            bad.push(`cut off ${box.scrollWidth - box.clientWidth}px past the edge of .${box.className}: ${out ? out.outerHTML.slice(0, 110) : "words"}`);
        }
    }
    const pen = document.createElement('canvas').getContext('2d');
    for (const list of document.querySelectorAll('select:not([multiple])')) {
        if (!drawn(list) || !list.selectedOptions.length) continue;
        const s = getComputedStyle(list);
        pen.font = s.font;
        const room = list.clientWidth - parseFloat(s.paddingLeft) - parseFloat(s.paddingRight);
        const wide = pen.measureText(list.selectedOptions[0].text.trim()).width + 18;  // and its arrow
        if (wide > room + 1) bad.push(`"${list.selectedOptions[0].text.trim()}" is ${Math.round(wide)}px in a list with room for ${Math.round(room)}px`);
    }
    return bad;
}"""


def first(page, start, path):
    """The address of the first link on a page that begins with path."""
    page.goto(url + start)
    found = page.eval_on_selector_all("table.list a", "(all, p) => all.map(a => a.getAttribute('href')).filter(h => h.startsWith(p) && !h.includes('?'))", path)
    return found[0] if found else None


with sync_playwright() as p:
    browser = p.chromium.launch()
    context = browser.new_context(viewport={"width": 1440, "height": 900})
    page = context.new_page()
    page.goto(url + "/login")
    page.fill("#name", "morgan")
    page.fill("#token", "demo-password-123")
    page.click("button.primary")
    page.wait_for_url(url + "/")
    pages = {"/account", "/jobs/new", "/add"}
    menu = page.eval_on_selector_all(".menu a", "all => all.map(a => a.getAttribute('href'))")
    for path in menu:
        page.goto(url + path)
        pages.add(path)
        pages.update(page.eval_on_selector_all(".tabs a", "all => all.map(a => a.getAttribute('href'))"))
    for start, path in (("/", "/devices/"), ("/jobs", "/jobs/"), ("/policies", "/jobs/")):
        one = first(page, start, path)
        if one:
            pages.add(one)
        else:
            fails += 1
            print("  FAIL  no link to %s on %s" % (path, start))
    if len(pages) < 25:
        fails += 1
        print("  FAIL  only %d pages were found: %s" % (len(pages), " ".join(sorted(pages))))
    for width in (1440, 390):
        page.set_viewport_size({"width": width, "height": 900})
        whole = 0
        for path in sorted(pages):
            answer = page.goto(url + path)
            bad = page.evaluate(LOOK, LEAST)
            if answer.status != 200:
                bad.append("HTTP %d" % answer.status)
            if bad:
                fails += 1
                print("  FAIL  %s at %dpx: %s" % (path, width, "; ".join(bad)))
                page.screenshot(path=os.path.join(shots, "%s-%d.png" % (path.strip("/").replace("/", "-") or "home", width)))
            else:
                whole += 1
        print("  %s %d of %d pages at %dpx keep their distance" % ("ok   " if whole == len(pages) else "     ", whole, len(pages), width))
    browser.close()

sys.exit(1 if fails else 0)
