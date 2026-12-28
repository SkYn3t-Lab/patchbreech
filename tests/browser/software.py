#!/usr/bin/env python3
"""Check the job form's software box in a real browser.

  software.py <portal address> <folder for pictures of the pages>

Against a portal started by tools/demo.sh. morgan, an admin, opens one
device's software, presses Uninstall beside a package and reads the job
form that opens, filled in. Nothing is saved, so the other checks count
what the demo holds. Needs Playwright. tests/browser/run.sh runs it.
"""
import os
import sys

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
shots = os.path.join(out, "software")
os.makedirs(shots, exist_ok=True)
fails = 0


def check(what, got, want):
    global fails
    if got == want:
        print("  ok    " + what)
    else:
        fails += 1
        print("  FAIL  %s: got %r, want %r" % (what, got, want))


def overflows(page):
    return page.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth")


with sync_playwright() as p:
    browser = p.chromium.launch()
    page = browser.new_context(viewport={"width": 1440, "height": 900}).new_page()
    errors = []
    page.on("console", lambda m: errors.append(m.text) if m.type == "error" else None)
    page.goto(url + "/login")
    page.fill("#name", "morgan")
    page.fill("#token", "demo-password-123")
    page.click("button.primary")
    page.wait_for_url(url + "/")

    print("1. Uninstall beside a package opens the job form, filled in")
    page.goto(url + "/inventory/software?q=nginx")
    row = page.locator("tr", has_text="nginx").first
    page.screenshot(path=os.path.join(shots, "list.png"), full_page=True)
    row.locator("button[value=uninstall]").click()
    page.wait_for_url(url + "/software/job")
    check("what to do", page.input_value("#sw_do"), "uninstall")
    check("from where", page.input_value("#sw_source"), "apt")
    check("the name", page.input_value("#sw_names"), "nginx")
    check("no updates are installed", page.is_checked("input[name=mode][value=none]"), True)
    page.screenshot(path=os.path.join(shots, "form.png"), full_page=True)

    print("2. at a phone's width")
    page.set_viewport_size({"width": 390, "height": 844})
    check("the form is no wider than the screen", overflows(page), False)
    check("no errors in the console", errors, [])
    browser.close()

sys.exit(1 if fails else 0)
