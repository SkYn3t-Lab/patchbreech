#!/usr/bin/env python3
"""Check in a real browser the pages of limits, package checks, vendor
releases and what is out of date inside containers.

  browser-limits.py <portal address> <folder for pictures of the pages>

Against a portal started by tools/demo.sh: morgan, an administrator, holds
an agent to its server's version, saves a check with its repair, says where
a program comes from, is told when one cannot be checked, and gives a job an
order; then looks at a container that has something out of date inside. sam,
a viewer, is given none of the forms. Every page is also read at a phone's
width. What was made is deleted at the end.

The pictures go into <folder>/limits. Needs Playwright.
tools/browser-test.sh runs it.
"""
import os
import sys

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
shots = os.path.join(out, "limits")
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
    page.on("console", lambda m: faults.append(m.text) if m.type == "error" and "400" not in m.text else None)
    page.on("pageerror", lambda e: faults.append(str(e)))
    page.goto(url + "/login")
    page.fill("#name", name)
    page.fill("#token", "demo-password-123")
    page.click("button.primary")
    page.wait_for_url(url + "/")
    return page

def table(page):
    return " ".join(" ".join(page.locator("table.list tbody").all_text_contents()).split())

def picture(page, name):
    page.screenshot(path="%s/%s.png" % (shots, name), full_page=True)

faults = []
with sync_playwright() as p:
    browser = p.chromium.launch()
    wide = browser.new_context(viewport={"width": 1440, "height": 900}, device_scale_factor=2)
    page = sign_in(wide, "morgan")

    print("1. a name held to the version of something on another device")
    page.goto(url + "/held")
    page.fill("#pattern", "curl")
    page.fill("#limit_name", "openssl")
    page.select_option("#limit_device", label="web-01")
    page.click("aside button.primary")
    check("it is listed with what it may not pass", "never newer than openssl on web-01, now at 3.0.13-0ubuntu3.5" in table(page), True)
    picture(page, "held")
    page.fill("#pattern", "nginx")
    page.fill("#limit_name", "openssl")
    page.click("aside button.primary")
    check("a limit with no device is refused, and says why", page.locator("p.flash.danger").count(), 1)
    check("what was typed is still there", page.input_value("#limit_name"), "openssl")

    print("2. a check tied to a package")
    page.goto(url + "/")
    page.goto(url + "/package-checks")
    page.fill("#name", "The site still answers")
    page.fill("#package", "nginx*")
    page.select_option("#script", label="health-check")
    page.select_option("#repair", label="drain-node")
    page.select_option("aside #device", label="web-01")
    page.click("aside button.primary")
    check("it is listed, with its scripts and where", all(w in table(page) for w in ("The site still answers", "health-check, repaired by drain-node", "nginx*", "web-01")), True)
    picture(page, "checks")

    print("3. a program from its maker's release page")
    page.goto(url + "/vendor-releases")
    for name, value in {"name": "tool", "path": "/usr/local/bin/tool", "version_args": "version", "repo": "example/tool", "file": "tool_{version}_linux_x64.tar.gz", "member": "tool"}.items():
        page.fill("#" + name, value)
    page.click("aside button.primary")
    check("one that nothing vouches for is refused, and says why", "cannot be checked" in page.locator("p.flash.danger").text_content(), True)
    check("what was typed is still there", page.input_value("#file"), "tool_{version}_linux_x64.tar.gz")
    page.fill("#sum", "tool_{version}_checksums.txt")
    page.click("aside button.primary")
    check("with its maker's sums it is listed", "tool" in table(page) and "example/tool" in table(page), True)
    picture(page, "releases")

    print("4. a job in an order")
    page.goto(url + "/jobs/new")
    if not page.locator("#order").is_visible():
        page.locator("details:has(#order) > summary").first.click()
    check("the field can be reached and typed in", page.locator("#order").is_visible(), True)
    page.fill("#order", "linux, windows")
    page.locator("#order").scroll_into_view_if_needed()
    page.screenshot(path=shots + "/order.png")
    dell = page.locator("input[name=provider][value=dell-update]")
    check("firmware can be named", (dell.is_visible(), dell.is_checked()), (True, False))
    dell.locator("xpath=..").click()
    check("by a click on its words", dell.is_checked(), True)
    dell.scroll_into_view_if_needed()
    page.screenshot(path=shots + "/kinds.png")

    print("5. what is out of date inside a container")
    page.goto(url + "/containers?show=late")
    check("the one that has something is listed", page.locator("table.list tbody tr").count(), 1)
    check("with how many, and how many for security", "2 1 security" in table(page), True)
    picture(page, "containers")
    page.click("table.list td.name a")
    check("its page names them, with the newer version", all(w in table(page) for w in ("libcrypto3", "3.3.9-r0", "CVE-2026-0001")), True)
    check("and what helps", "wait for whoever makes the image" in page.locator("main, body").first.text_content(), True)
    picture(page, "container")
    container = page.url

    print("6. at a phone's width")
    narrow = browser.new_context(viewport={"width": 390, "height": 844}, device_scale_factor=2)
    phone = sign_in(narrow, "morgan")
    for name, path in {"held": "/held", "checks": "/package-checks", "releases": "/vendor-releases", "containers": "/containers", "container": container[len(url):], "jobform": "/jobs/new"}.items():
        phone.goto(url + path)
        check("%s: the page is no wider than the phone" % name, phone.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth"), False)
        check("%s: no words run out of their place" % name, phone.eval_on_selector_all(
            "table.list td", "all => all.filter(c => c.scrollWidth > c.clientWidth + 1).map(c => c.textContent.trim().slice(0, 40))"), [])
        picture(phone, name + "-phone")

    print("7. a viewer has none of the forms")
    viewer = sign_in(browser.new_context(viewport={"width": 1440, "height": 900}), "sam")
    for path in ("/held", "/package-checks", "/vendor-releases"):
        viewer.goto(url + path)
        check(path + ": no form that changes anything", viewer.locator("form[method=post]:not([action='/logout'])").count(), 0)

    print("8. all of it is deleted")
    for path in ("/held", "/package-checks", "/vendor-releases"):
        page.goto(url + path)
        page.locator("form[action$='/delete'] button").first.click()
        check(path + ": nothing is left", page.locator("form[action$='/delete']").count(), 0)
    check("no page had a fault", faults, [])
    browser.close()

print()
print("all passed" if fails == 0 else "%d failed" % fails)
sys.exit(1 if fails else 0)
