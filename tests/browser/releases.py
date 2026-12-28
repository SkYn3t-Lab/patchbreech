#!/usr/bin/env python3
"""Check the Vendor releases page in a real browser.

  releases.py <portal address> <folder for pictures of the pages>

Against a portal started by tools/demo.sh: morgan, an administrator, opens
the page by its tab, takes each definition that is ready to use into the
form, saves Trivy's for one device, changes it and finds everything else as
it was, is told what is wrong with one that nothing would check, and deletes
it. sam, a viewer, sees the program and no form or button. The page is also
read at a phone's width. Nothing is left of it at the end.

The pictures go into <folder>/releases. Needs Playwright.
tests/browser/run.sh runs it.
"""
import os
import sys

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
shots = os.path.join(out, "releases")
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


FIELDS = """() => Object.fromEntries([...document.querySelectorAll('aside form [name]')]
    .filter(e => !['csrf', 'id'].includes(e.name))
    .map(e => [e.name, e.type === 'checkbox' ? e.checked : e.value]))"""


def rows(page):
    return page.eval_on_selector_all("table.list tbody tr", "all => all.map(r => r.querySelector('td.name a, td.name').firstChild.textContent.trim())")


with sync_playwright() as p:
    browser = p.chromium.launch()
    context = browser.new_context(viewport={"width": 1440, "height": 900})
    faults = []
    page = sign_in(context, "morgan")
    page.on("pageerror", lambda e: faults.append(str(e)))
    page.on("console", lambda m: faults.append(m.text) if m.type == "error" and "422" not in m.text and "400" not in m.text else None)

    print("1. what is ready to use")
    page.click(".menu a:text-is('Patches')")
    page.click(".tabs a:text-is('Vendor releases')")
    check("the page has no program yet", rows(page), [])
    ready = page.eval_on_selector_all("aside .hint a[href*='ready=']", "all => all.map(a => [a.textContent, a.href])")
    check("there are more than twenty", len(ready) > 20, True)
    empty = []
    for name, link in ready:
        page.goto(link)
        has = page.evaluate(FIELDS)
        if not (has["name"] and has["path"] and has["file"] and (has["repo"] or has["version_url"]) and (has["sum"] or has["key"] or has["signer"])):
            empty.append(name)
    check("each fills the form, with where it comes from and what it is held to", empty, [])

    print("2. Trivy, for one device")
    page.goto(dict(ready)["Trivy"])
    typed = page.evaluate(FIELDS)
    page.select_option("#device", label="web-01")
    page.screenshot(path=os.path.join(shots, "ready.png"), full_page=True)
    page.click("aside button.primary")
    check("it is listed", rows(page), ["Trivy"])
    check("and where it goes", "web-01" in page.inner_text("table.list td[data-label=Where]"), True)
    page.click("table.list a:text-is('Trivy')")
    kept = page.evaluate(FIELDS)
    check("everything typed was kept", {k: v for k, v in kept.items() if k != "device"}, {k: v for k, v in typed.items() if k != "device"})

    print("3. a change")
    page.fill("#line", "0.70")
    page.fill("#restart_code", "1")
    page.click("aside button.primary")
    check("a status only an installer has is refused with a reason", page.locator(".flash.danger").count(), 1)
    page.fill("#restart_code", "")
    page.fill("#after", "true")
    page.click("aside button.primary")
    check("it is one program still", rows(page), ["Trivy"])
    check("that stays on its line", "stays on 0.70" in page.inner_text("table.list"), True)
    page.click("table.list a:text-is('Trivy')")
    now = page.evaluate(FIELDS)
    check("and nothing else changed", {k: (kept[k], v) for k, v in now.items() if v != kept[k]}, {"line": (kept["line"], "0.70"), "after": ("", "true")})

    print("4. one that nothing would check")
    page.goto(url + "/vendor-releases")
    page.fill("#name", "tool")
    page.fill("#path", "/usr/local/bin/tool")
    page.fill("#repo", "example/tool")
    page.fill("#file", "tool_{version}")
    page.click("aside button.primary")
    check("is refused with a reason", page.locator(".flash.danger").count(), 1)
    print("        it says: " + " ".join(page.locator(".flash.danger").first.inner_text().split()))
    check("and what was typed is still there", page.input_value("#file"), "tool_{version}")
    page.goto(url + "/vendor-releases")
    check("and it is not listed", rows(page), ["Trivy"])

    print("5. a phone, and a viewer")
    page.set_viewport_size({"width": 390, "height": 844})
    check("the page fits a phone", page.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth"), False)
    page.screenshot(path=os.path.join(shots, "phone.png"), full_page=True)
    page.set_viewport_size({"width": 1440, "height": 900})
    other = browser.new_context(viewport={"width": 1440, "height": 900})
    sam = sign_in(other, "sam")
    sam.goto(url + "/vendor-releases")
    check("sam sees the program", rows(sam), ["Trivy"])
    check("and neither form nor button", sam.locator(".columns aside form, table.list button").count(), 0)
    other.close()

    print("6. deleted")
    page.click("table.list button.danger")
    check("nothing is left", rows(page), [])
    check("the browser reported no fault", faults, [])
    browser.close()

print("\nall passed" if not fails else "\n%d failed" % fails)
sys.exit(1 if fails else 0)
