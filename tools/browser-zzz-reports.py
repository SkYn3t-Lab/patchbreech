#!/usr/bin/env python3
"""Check the Reports, End of support and Software rules pages in a real browser.

  browser-zzz-reports.py <portal address> <folder for pictures of the pages>

Against a portal started by tools/demo.sh, after the other checks:
tools/browser-test.sh runs them in the order of their names, and this one
sets up a report, which they do not expect to find.

morgan, an admin, sets up a report of the Devices page, has it made at
once, downloads what it made and finds the spreadsheet of the devices in
it, turns the report off and on, and removes it. She reads the End of
support page, narrows it by a state, and follows the Overview's count to
it. She makes a rule about software, sees what breaks it, is refused a
rule that cannot be checked with the form left as she typed it, and
deletes the rule. The pages are measured at a phone's width, and the
browser's console must stay free of errors.

The pictures go into <folder>/reports. Needs Playwright.
tools/browser-test.sh runs it.
"""
import os
import sys

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
shots = os.path.join(out, "reports")
os.makedirs(shots, exist_ok=True)
fails = 0


def check(what, got, want):
    global fails
    if got == want:
        print("  ok    " + what)
    else:
        fails += 1
        print("  FAIL  %s: got %r, want %r" % (what, got, want))


def sign_in(context, name, password):
    page = context.new_page()
    page.goto(url + "/login")
    page.fill("#name", name)
    page.fill("#token", password)
    page.click("button.primary")
    page.wait_for_url(url + "/")
    return page


def overflows(page):
    return page.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth")


with sync_playwright() as p:
    browser = p.chromium.launch()
    desk = browser.new_context(viewport={"width": 1440, "height": 900}, accept_downloads=True)
    page = sign_in(desk, "morgan", "demo-password-123")
    errors = []
    page.on("console", lambda m: errors.append(m.text) if m.type == "error" else None)
    page.on("pageerror", lambda e: errors.append(str(e)))

    print("1. a report is set up")
    page.click("nav.menu a:has-text('Reports')")
    page.wait_for_url(url + "/reports")
    check("the menu leads to the Reports page, which has none yet", page.locator("table.list tbody tr").count(), 0)
    page.fill("#name", "Every device, daily")
    page.select_option("#of", "/|")
    page.select_option("#every", "day")
    page.fill("#hour", "6")
    page.fill("#keep", "3")
    page.click("form[action='/reports'] button.primary")
    page.wait_for_load_state()
    row = page.locator("table.list tbody tr", has_text="Every device, daily")
    check("it is listed, with when it is made and nothing made yet",
          [row.count(), "every day at 06:00" in row.text_content(), "nothing yet" in row.text_content()], [1, True, True])

    print("2. it is made at once and what it made is the Devices page's spreadsheet")
    row.locator("button:has-text('Make it now')").click()
    page.wait_for_load_state()
    row = page.locator("table.list tbody tr", has_text="Every device, daily")
    made = row.locator("a.whole")
    check("the page lists what it made", [made.count(), "lines" in row.text_content(), "made nothing" in row.text_content()], [1, True, False])
    page.screenshot(path=os.path.join(shots, "reports.png"))
    with page.expect_download() as got:
        made.first.click()
    path = os.path.join(shots, "made.csv")
    got.value.save_as(path)
    sheet = open(path, encoding="utf-8").read()
    devices = page.evaluate("async () => (await (await fetch('/devices.csv')).text())")
    check("the download is named for the report", got.value.suggested_filename.startswith("patchbreech-report-Every-device--daily-"), True)
    check("and holds what the Devices page's own spreadsheet holds", [sheet.splitlines()[0].startswith("device,"), sheet == devices], [True, True])

    print("3. it is turned off, turned on and removed")
    row.locator("button:has-text('Turn off')").click()
    page.wait_for_load_state()
    row = page.locator("table.list tbody tr", has_text="Every device, daily")
    check("turned off, it says so and offers to be turned on", ["turned off" in row.text_content(), row.locator("button:has-text('Turn on')").count()], [True, 1])
    row.locator("button:has-text('Turn on')").click()
    page.wait_for_load_state()
    row = page.locator("table.list tbody tr", has_text="Every device, daily")
    check("turned on, it says when it is made next", "next " in row.text_content(), True)
    row.locator("button:has-text('Remove')").click()
    page.wait_for_load_state()
    check("removed, the page has no report", page.locator("table.list tbody tr").count(), 0)

    print("4. the End of support page")
    page.goto(url + "/overview")
    tile = page.locator("a.tile", has_text="past its end of support")
    check("the Overview counts the devices on a system past its end of support", tile.count(), 1)
    tile.click()
    page.wait_for_url(url + "/support?state=ended")
    check("and its count leads to them, the page narrowed to what has ended", page.locator("a.chip.on").first.text_content().split()[0] in ("support", "every"), True)
    page.goto(url + "/support")
    rows = page.locator("table.list tbody tr").count()
    check("every device of the demo is listed with what is known of its system", rows > 0, True)
    states = page.eval_on_selector_all("table.list tbody tr td[data-label=Support] .label", "all => all.map(l => l.textContent.trim())")
    check("each with one of the states the page knows", sorted(set(states) - {"ended", "ending", "supported", "rolling", "not known"}), [])
    page.screenshot(path=os.path.join(shots, "support.png"), full_page=True)
    print("5. a rule about software")
    page.click("nav.menu a:has-text('Inventory')")
    page.click("nav.tabs a:has-text('Software rules')")
    page.wait_for_url(url + "/rules")
    check("the menu leads to the Software rules page, which has none yet", page.locator("table.list tbody tr").count(), 0)
    page.fill("#name", "The agent everywhere")
    page.fill("#pattern", "zz-no-such-package*")
    page.select_option("#must", "present")
    page.click("form[action='/settings/rules'] button.primary")
    page.wait_for_url(url + "/rules")
    row = page.locator("table.list tbody tr", has_text="The agent everywhere")
    broken = row.locator("td[data-label='Break it'] .label").text_content().strip()
    check("the rule is listed, and devices break it, since nothing has such a package", [row.count(), broken.isdigit() and int(broken) > 0], [1, True])
    row.locator("a", has_text="The agent everywhere").click()
    page.wait_for_load_state()
    found = page.locator("table.list tbody tr", has_text="breaks it")
    check("opened, it lists as many devices as it counted, each with what to do",
          [found.count(), "Install it." in found.first.text_content()], [int(broken), True])
    page.screenshot(path=os.path.join(shots, "rules.png"), full_page=True)
    page.fill("#name", "Half a rule")
    page.fill("#pattern", "openssl")
    page.select_option("#must", "atleast")
    before = len(errors)
    page.click("form[action='/settings/rules'] button.primary")
    page.wait_for_load_state()
    check("a rule about a version without a kind is refused, and the form keeps what was typed",
          ["needs a kind of package" in page.locator("p.flash.danger").text_content(), page.input_value("#name"), page.input_value("#pattern")], [True, "Half a rule", "openssl"])
    # The refusal is answered 400, which a browser notes in its console: that
    # one line is the refusal itself, and is taken out so that anything else
    # still fails the last check.
    check("the browser notes the refusal, once", ["400" in e for e in errors[before:]], [True])
    del errors[before:]
    page.goto(url + "/rules")
    page.locator("table.list tbody tr", has_text="The agent everywhere").locator("button:has-text('Delete')").click()
    page.wait_for_load_state()
    check("deleted, the page has no rule", page.locator("table.list tbody tr").count(), 0)
    check("the browser reported no error on any of these pages", errors, [])

    print("6. at a phone's width")
    narrow = browser.new_context(viewport={"width": 390, "height": 844}, device_scale_factor=2)
    page = sign_in(narrow, "morgan", "demo-password-123")
    for name, path in [("reports", "/reports"), ("support", "/support"), ("rules", "/rules")]:
        page.goto(url + path)
        check("the %s page fits" % name, overflows(page), False)
        page.screenshot(path=os.path.join(shots, "narrow-%s.png" % name), full_page=True)
    browser.close()

print()
print("all passed" if fails == 0 else "%d failed" % fails)
sys.exit(1 if fails else 0)
