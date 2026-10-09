#!/usr/bin/env python3
"""Check the Security settings page in a real browser.

  browser-settings.py <portal address> <folder for pictures of the pages>

Against a portal started by tools/demo.sh, whose made-up devices report how
their security settings were found: sam, a viewer, opens the page from the
menu and reads it the way a person would. The test checks the totals, the
order of the checks and of the devices, each filter, the page for one
device with what was found and how to put it right, the way there from a
device's own page, and the spreadsheet. It does so at a desk's width and at
a phone's, in two of the colour themes, and once with scripts turned off,
and checks each time that the page fits and reports no fault of its own.

The pictures go into <folder>/settings. Needs Playwright.
tools/browser-test.sh runs it.
"""
import os
import sys

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
shots = os.path.join(out, "settings")
os.makedirs(shots, exist_ok=True)
fails = 0

TOTALS = "24 different checks on 5 devices, 41 results in all. 15 failed, 2 could not be checked, 22 passed and 2 do not apply."


def check(what, got, want):
    global fails
    if got == want:
        print("  ok    " + what)
    else:
        fails += 1
        print("  FAIL  %s: got %r, want %r" % (what, got, want))


def sign_in(context):
    page = context.new_page()
    page.goto(url + "/login")
    page.fill("#name", "sam")
    page.fill("#token", "demo-password-123")
    page.click("button.primary")
    return page


def checks(page):
    """The checks a page lists, in its order."""
    return [row.get_attribute("data-check") for row in page.locator("tr[data-check]").all()]


def overflows(page):
    return page.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth")


def spills(page):
    """How many cells, fields and labels reach past the box they are in."""
    return page.eval_on_selector_all(
        ".box td, .box th, .box select, .box input[type=text], .box button, .box .label, .box .chip",
        "all => all.filter(e => e.offsetParent !== null && e.getBoundingClientRect().right > e.closest('.box').getBoundingClientRect().right + 1).length")


def colour(page, name):
    """The colour the stylesheet's variable of that name is, as the browser draws it."""
    return page.evaluate("""name => { const e = document.createElement('span'); e.style.color = 'var(' + name + ')';
        document.body.appendChild(e); const c = getComputedStyle(e).color; e.remove(); return c; }""", name)


def drawn(page, selector):
    return page.eval_on_selector(selector, "e => getComputedStyle(e).color")


with sync_playwright() as p:
    browser = p.chromium.launch()
    step = 0
    for width, height, phone in ((1440, 900, False), (390, 844, True)):
        for palette, version in (("fox", "dark"), ("fern", "light")):
            step += 1
            size = "phone" if phone else "desk"
            print("%d. %s, %s %s" % (step, "a phone's width" if phone else "a desk's width", palette, version))
            context = browser.new_context(viewport={"width": width, "height": height}, device_scale_factor=2 if phone else 1, is_mobile=phone, has_touch=phone, accept_downloads=True)
            page = sign_in(context)
            faults, refused = [], []
            page.on("pageerror", lambda e: faults.append(str(e)))
            page.on("console", lambda m: faults.append(m.text) if m.type == "error" else None)
            page.on("response", lambda r: refused.append("%d %s" % (r.status, r.url)) if r.status >= 400 else None)
            page.goto(url + "/account")
            page.check("input[name=palette][value=%s]" % palette)
            page.check("input[name=theme][value=%s]" % version)
            page.click("button:has-text('Save appearance')")

            page.goto(url + "/")
            check("the menu has the page, between the vulnerabilities and the inventory",
                  page.eval_on_selector_all("nav.menu a", "all => all.map(a => a.textContent.trim())")[4:7], ["Vulnerabilities", "Security settings", "Inventory"])
            if phone:
                page.goto(url + "/security-settings")
            else:
                page.click("nav.menu a[href='/security-settings']")
            check("the page opens, and the menu marks it", [page.locator("h1").inner_text(), page.locator("nav.menu a[aria-current=page]").inner_text()], ["Security settings", "Security settings"])
            check("it is drawn in the chosen theme", page.evaluate("[document.documentElement.dataset.palette, document.documentElement.dataset.theme || 'dark']"), [palette, version])
            check("it says how many checks, devices and results, result by result", TOTALS in page.locator("p.sub").inner_text(), True)
            listed = checks(page)
            check("every check is listed once", [len(listed), len(set(listed))], [24, 24])
            check("the checks failed on the most devices come first, by name among equals", listed[:3], ["fw-incoming", "updates-automatic", "ssh-password-auth"])
            check("a check counts the devices it failed on, and names none",
                  page.eval_on_selector_all("tr[data-check=fw-incoming] td[data-label='Failed on'] a", "all => all.map(a => a.textContent)"), ["2 devices"])
            check("and the devices that could not check it",
                  page.eval_on_selector_all("tr[data-check=bsd-ssh-root-login] td[data-label='Could not be checked on'] a", "all => all.map(a => a.textContent)"), ["1 device"])
            check("each result has its count to choose it by", page.eval_on_selector_all(".chips a.chip", "all => all.map(a => a.textContent.trim().replace(/\\s+/g, ' '))"),
                  ["all", "failed 15", "could not be checked 2", "passed 22", "does not apply 2"])
            check("the devices are listed, the most failures first", page.eval_on_selector_all("tr[data-device]", "all => all.map(r => r.dataset.device)"),
                  ["db-01", "web-01", "build-win", "bsd-gw", "attic-nas"])
            check("each with its counts", page.eval_on_selector_all("tr[data-device=bsd-gw] td:not(.name)", "all => all.map(td => td.lastElementChild ? td.lastElementChild.textContent : td.textContent.trim())"),
                  ["2", "2", "2", "0", "freebsd-1"])
            check("the device that reports none is counted", page.locator("#silent").inner_text().startswith("1 device reports no security settings. "), True)
            check("the three results are drawn in the theme's own colours for wrong, unsure and right",
                  [drawn(page, "tr[data-device=bsd-gw] a.label.danger"), drawn(page, "tr[data-device=bsd-gw] a.label.warn")], [colour(page, "--danger"), colour(page, "--warn")])
            check("the page fits", [overflows(page), spills(page)], [False, 0])
            page.screenshot(path="%s/across-%s-%s-%s.png" % (shots, size, palette, version), full_page=True)

            # The filters.
            page.click(".chips a.chip:has-text('failed')")
            listed = checks(page)
            check("choosing failed leaves the checks that failed somewhere", [len(listed), listed[0], page.locator(".chips a.chip.on").inner_text().split()[0]], [12, "fw-incoming", "failed"])
            page.fill("form.search input[name=q]", "ssh")
            page.click("form.search button")
            check("searching keeps the result chosen and narrows by words", checks(page), ["ssh-password-auth", "ssh-root-login", "ssh-x11-forwarding"])
            page.select_option("form.search select[name=device]", label="db-01")
            page.click("form.search button")
            check("choosing a device shows that device's own, with the result and the words kept", [checks(page), page.input_value("form.search input[name=q]"), page.locator(".chips a.chip.on").inner_text().split()[0]],
                  [["ssh-root-login", "ssh-password-auth"], "ssh", "failed"])
            page.click(".chips a.chip:has-text('all')")
            page.fill("form.search input[name=q]", "")
            page.click("form.search button")
            results = page.eval_on_selector_all("tr[data-check]", "all => all.map(r => r.dataset.result)")
            check("with no filter, all of the device's checks, what failed first", results, ["failed"] * 4 + ["passed"] * 6)
            check("its totals are its own", "of 10 checks, 4 failed, 0 could not be checked, 6 passed and 0 do not apply." in page.locator("p.sub").inner_text(), True)
            row = page.locator("tr[data-check=ssh-root-login]")
            check("a failed check says what it expects, why, what was found and how to put it right",
                  [row.locator("strong").inner_text(), "the first thing guessed" in row.locator("td >> nth=0").inner_text(), "NIST SP 800-53 Rev. 5 AC-17" in row.locator("td >> nth=0").inner_text(),
                   row.locator("td >> nth=1").inner_text().replace("Result ", ""), row.locator("td >> nth=2").inner_text().replace("Found ", ""), row.locator("td >> nth=3").inner_text().replace("To put it right ", "")],
                  ["Root cannot sign in over SSH with a password", True, True, "failed", "PermitRootLogin is yes.", "Set PermitRootLogin prohibit-password in /etc/ssh/sshd_config, then reload the SSH server."])
            check("failed and passed are drawn in the theme's colours", [drawn(page, "tr[data-result=failed] .label"), drawn(page, "tr[data-result=passed] .label")], [colour(page, "--danger"), colour(page, "--ok")])
            check("the device's page fits", [overflows(page), spills(page)], [False, 0])
            page.screenshot(path="%s/device-%s-%s-%s.png" % (shots, size, palette, version), full_page=True)

            # From the checks across devices to one check on one device.
            page.goto(url + "/security-settings")
            page.click("tr[data-check=fw-incoming] td[data-label='Failed on'] a")
            check("a check's count leads to its devices on the Devices page, which says which they are",
                  [page.locator("h1").inner_text(), sorted(page.eval_on_selector_all("td.name a", "all => all.map(a => a.textContent)")), page.locator("span.chip.on").inner_text()],
                  ["Devices", ["attic-nas", "web-01"], "failing fw-incoming"])
            page.click("td.name a:has-text('web-01')")
            page.goto(url + "/security-settings?device=" + page.url.rsplit("/", 1)[1] + "&q=fw-incoming")
            check("and a device there shows that check on it", [checks(page), page.locator("tr[data-check] td >> nth=2").inner_text().replace("Found ", "")],
                  [["fw-incoming"], "No rule filters incoming traffic: nftables has no ruleset and ufw is inactive."])
            page.goto(url + "/security-settings")
            page.click("tr[data-device=bsd-gw] a.label.warn")
            check("a device's count of what could not be checked leads to those, each with its reason",
                  [checks(page), "patchbreech was not running as root here, which this needs." in page.locator("tr[data-check=bsd-ssh-root-login] td >> nth=2").inner_text()],
                  [["bsd-ssh-root-login", "bsd-ssh-password-auth"], True])
            check("what could not be checked is drawn in the theme's colour for unsure", drawn(page, "tr[data-result=not_checked] .label"), colour(page, "--warn"))

            # From a device's own page.
            page.goto(url + "/")
            page.click("table.list td.name a:has-text('build-win')")
            part = page.locator("#security-settings")
            check("a device's own page counts its results", part.locator(".label").all_inner_texts(), ["3 failed", "4 passed"])
            check("the device's page still fits", overflows(page), False)
            part.locator("a:has-text('All 8 checks')").click()
            check("and leads to every one of them", [len(checks(page)), page.input_value("form.search select[name=device]") != ""], [8, True])
            page.click("p.sub a:has-text('build-win')")
            check("and the page leads back to the device", page.locator("h1").inner_text(), "build-win")
            page.goto(url + "/")
            page.click("table.list td.name a:has-text('dev-arch')")
            check("a device that reports none has no such part on its page", page.locator("#security-settings").count(), 0)

            # The spreadsheet.
            page.goto(url + "/security-settings")
            with page.expect_download() as got:
                page.click("a.button:has-text('spreadsheet')")
            sheet = open(got.value.path(), encoding="utf-8").read().splitlines()
            check("the spreadsheet downloads under a name with the day", got.value.suggested_filename.startswith("patchbreech-security-settings-20") and got.value.suggested_filename.endswith(".csv"), True)
            check("with a heading and a line for each result", [len(sheet), sheet[0].split(",")[:6]], [42, ["device", "set of checks", "check", "group", "what it checks", "result"]])
            check("a line says what was found and how to put it right", [line for line in sheet if line.startswith("db-01,linux-1,ssh-root-login,")],
                  ['db-01,linux-1,ssh-root-login,ssh,Root cannot sign in over SSH with a password,failed,PermitRootLogin is yes.,,"Set PermitRootLogin prohibit-password in /etc/ssh/sshd_config, then reload the SSH server.","The root account exists on every machine, so a password for it is the first thing guessed.",NIST SP 800-53 Rev. 5 AC-17'])
            check("no page reported a fault of its own, and nothing asked for was refused", [faults, refused], [[], []])
            context.close()

    step += 1
    print("%d. with scripts turned off" % step)
    context = browser.new_context(viewport={"width": 1440, "height": 900}, java_script_enabled=False)
    page = sign_in(context)
    page.click("nav.menu a[href='/security-settings']")
    check("the page opens with everything on it", [page.locator("h1").inner_text(), page.locator("tr[data-check]").count(), page.locator("tr[data-device]").count(), TOTALS in page.locator("p.sub").inner_text()],
          ["Security settings", 24, 5, True])
    page.click(".chips a.chip:has-text('could not be checked')")
    check("a result is chosen by its link", checks(page), ["bsd-ssh-root-login", "bsd-ssh-password-auth"])
    page.click(".chips a.chip:has-text('all')")
    page.select_option("form.search select[name=device]", label="web-01")
    page.fill("form.search input[name=q]", "firewall")
    page.click("form.search button")
    check("a device and words are chosen in the form", [checks(page), page.locator("tr[data-check] td >> nth=3").inner_text()],
          [["fw-incoming"], "Allow what must be reached, then turn the firewall on (ufw enable), or load an nftables ruleset whose input chain drops by default."])
    page.select_option("form.search select[name=device]", label="every device")
    page.fill("form.search input[name=q]", "zzzz")
    page.click("form.search button")
    check("words nothing has say so", [page.locator("tr[data-check]").count(), page.locator("p.body.meta >> nth=0").inner_text()], [0, "Nothing matches."])
    # Back to how the demo started, for whatever runs next.
    page.goto(url + "/account")
    page.check("input[name=palette][value=fox]")
    page.check("input[name=theme][value=dark]")
    page.click("button:has-text('Save appearance')")
    browser.close()

print()
print("all passed" if fails == 0 else "%d failed" % fails)
sys.exit(1 if fails else 0)
