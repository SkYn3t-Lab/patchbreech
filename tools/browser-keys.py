#!/usr/bin/env python3
"""Check the API key form in a real browser.

  browser-keys.py <portal address> <folder for pictures of the pages>

Against a portal started by tools/demo.sh: alex, an operator, makes API keys
on the account page the way a person would, at a desk's width and at a
phone's, in two of the colour themes, and once with scripts turned off. The
test checks what the form starts with, that the page fits, that the form's
fields are drawn in the theme's own colours, that the key that is made has
what was chosen, by asking the API with it, that the list says so, and that
revoking it ends it.

The pictures go into <folder>/keys. Needs Playwright.
tools/browser-test.sh runs it.
"""
import datetime
import json
import os
import re
import sys
import urllib.error
import urllib.request

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
shots = os.path.join(out, "keys")
os.makedirs(shots, exist_ok=True)
fails = 0


def check(what, got, want):
    global fails
    if got == want:
        print("  ok    " + what)
    else:
        fails += 1
        print("  FAIL  %s: got %r, want %r" % (what, got, want))


def ask(key, path=""):
    """What the API answers a key: its status and, when it is JSON, that."""
    request = urllib.request.Request(url + "/api/v2" + path, headers={"Authorization": "Bearer " + key})
    try:
        with urllib.request.urlopen(request, timeout=10) as answer:
            return answer.status, json.load(answer)
    except urllib.error.HTTPError as err:
        return err.code, None


def sign_in(context):
    page = context.new_page()
    page.goto(url + "/login")
    page.fill("#name", "alex")
    page.fill("#token", "demo-password-123")
    page.click("button.primary")
    page.goto(url + "/account")
    return page


def drawn(page, selector):
    return page.eval_on_selector(selector, "e => [getComputedStyle(e).backgroundColor, getComputedStyle(e).color, getComputedStyle(e).borderTopColor]")


today = None


def day(n):
    """The date n days from the portal's own today, which the form states
    as the first day a key may end on: the portal and this browser may be in
    different time zones, and the key's days are the portal's."""
    return str(datetime.date.fromisoformat(today) + datetime.timedelta(days=n))


FORM = "form[action='/account/keys']"

with sync_playwright() as p:
    browser = p.chromium.launch()
    made = 0
    for width, height, phone in ((1440, 900, False), (390, 844, True)):
        for palette, version in (("fox", "dark"), ("fern", "light")):
            where = "%s, %s %s" % ("a phone's width" if phone else "a desk's width", palette, version)
            print("%d. %s" % (made + 1, where))
            context = browser.new_context(viewport={"width": width, "height": height}, device_scale_factor=2 if phone else 1, is_mobile=phone, has_touch=phone)
            page = sign_in(context)
            today = page.get_attribute(FORM + " input[name=until]", "min")
            faults = []
            page.on("pageerror", lambda e: faults.append(str(e)))
            page.check("input[name=palette][value=%s]" % palette)
            page.check("input[name=theme][value=%s]" % version)
            page.click("button:has-text('Save appearance')")
            page.goto(url + "/account")
            check("the page is drawn in that theme", page.evaluate("[document.documentElement.dataset.palette, document.documentElement.dataset.theme || 'dark']"), [palette, version])
            check("the page fits", page.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth"), False)
            check("the form starts at 30 days, every device and no access to anything",
                  [page.input_value(FORM + " input[name=ends]:checked"), page.input_value(FORM + " input[name=where]:checked"),
                   page.eval_on_selector_all(FORM + " select", "all => all.map(s => s.value).filter(v => v !== 'none')")], ["30", "all", []])
            check("it offers an operator every permission a key can have", page.eval_on_selector_all(FORM + " select", "all => all.map(s => s.id.slice(2))"),
                  ["devices", "install", "restart", "scripts", "jobs", "inventory", "vulnerabilities", "tags", "activity", "overview"])
            # The fields of the form are drawn in the theme's colours: the same
            # as a text field, which the theme tests measure against the
            # stylesheet, and not the browser's own.
            text = drawn(page, FORM + " #label")
            check("a permission's list is drawn as a text field is", drawn(page, FORM + " #p_devices"), text)
            check("so is the date", drawn(page, FORM + " input[name=until]"), text)
            check("no field of the form is wider than the page", page.eval_on_selector_all(
                FORM + " select, " + FORM + " input", "all => all.filter(e => e.type !== 'hidden' && e.getBoundingClientRect().right > window.innerWidth + 1).length"), 0)
            check("each permission's list and its meaning lie inside the form's box, whole", page.eval_on_selector_all(FORM + " select", """all => all.filter(s => { const b = s.closest('.box').getBoundingClientRect(), r = s.getBoundingClientRect(), h = s.closest('.setting').querySelector('.hint').getBoundingClientRect(); return r.right > b.right + 1 || h.right > b.right + 1 || r.width < 80; }).length"""), 0)
            if phone:
                check("each permission's name, list and meaning are one under the other", page.eval_on_selector(
                    FORM + " .setting", "e => { const l = e.querySelector('label').getBoundingClientRect(), s = e.querySelector('select').getBoundingClientRect(); return s.top >= l.bottom - 1; }"), True)
            name = "wall %d" % (made + 1)
            page.fill(FORM + " #label", name)
            page.fill(FORM + " #about", "the screen by the door")
            page.check(FORM + " input[name=ends][value='7']")
            page.check(FORM + " input[name=where][value=chosen]")
            device = page.eval_on_selector(FORM + " input[name=device]", "e => [e.value, e.parentElement.textContent.trim()]")
            page.check(FORM + " input[name=device] >> nth=0")
            page.select_option(FORM + " #p_devices", "read")
            page.select_option(FORM + " #p_install", "write")
            page.screenshot(path="%s/form-%s-%s-%s.png" % (shots, "phone" if phone else "desk", palette, version), full_page=True)
            page.click(FORM + " button.primary")
            key = page.locator("pre.once").inner_text().strip()
            check("a key is made and shown", bool(re.fullmatch(r"pb_[0-9a-f]{12}_[0-9a-f]{48}", key)), True)
            made += 1
            status, me = ask(key)
            check("the API tells the key what was chosen", [status, me and me["key"]["name"], me and me["key"]["description"], me and me["key"]["ends"], me and me["key"]["devices"],
                                                          me and {k: v for k, v in me["key"]["permissions"].items() if v != "none"}],
                  [200, name, "the screen by the door", day(7), {"which": "chosen", "ids": [device[0]]}, {"devices": "read", "install": "write"}])
            status, devices = ask(key, "/devices")
            check("it reads the one device, and no job", [status, devices and [d["name"] for d in devices], ask(key, "/jobs")[0]], [200, [device[1]], 403])
            row = page.locator("tr:has(td.name:has-text('%s'))" % name)
            check("the list says what it has", [row.locator("summary").inner_text(), row.locator("td[data-label=Devices]").inner_text().replace("Devices ", ""),
                                               row.locator("td[data-label=Ends]").inner_text().replace("Ends ", ""), row.locator(".label.warn").inner_text()],
                  ["devices: read; install: write", "only 1 chosen device", day(7), "ends in 7 days"])
            # The count leads to the device; the list of keys names none.
            there = page.context.new_page()
            there.goto(url + row.locator("td[data-label=Devices] a").get_attribute("href"))
            check("the count of a key's devices leads to them on the Devices page",
                  [there.eval_on_selector_all("td.name a", "all => all.map(a => a.textContent)"), there.locator("span.chip.on").inner_text()],
                  [[device[1]], "chosen for the API key " + name])
            there.close()
            row.locator("summary").click()
            check("and every permission with its level", [row.locator("li[data-permission]").count(), row.locator("li[data-permission='Installing updates']").inner_text(),
                                                         row.locator("li[data-permission='Jobs and policies']").inner_text()], [10, "Installing updates: write", "Jobs and policies: no access"])
            check("the page still fits with the key listed and opened", page.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth"), False)
            page.screenshot(path="%s/list-%s-%s-%s.png" % (shots, "phone" if phone else "desk", palette, version), full_page=True)
            row.locator("button:has-text('Revoke')").click()
            check("revoked, it is gone from the list and no longer gets in", [page.locator("td.name:has-text('%s')" % name).count(), ask(key)[0]], [0, 401])
            check("no page reported a fault of its own", faults, [])
            context.close()

    print("%d. with scripts turned off" % (made + 1))
    context = browser.new_context(viewport={"width": 1440, "height": 900}, java_script_enabled=False)
    page = sign_in(context)
    page.fill(FORM + " #label", "no scripts")
    page.check(FORM + " input[name=ends][value=date]")
    page.fill(FORM + " input[name=until]", day(45))
    page.check(FORM + " input[name=where][value=tags]")
    page.check(FORM + " input[name=tag] >> nth=0")
    page.select_option(FORM + " #p_overview", "read")
    page.click(FORM + " button.primary")
    key = page.locator("pre.once").inner_text().strip()
    status, me = ask(key)
    check("a key is made with what was chosen", [status, me and me["key"]["ends"], me and me["key"]["devices"]["which"], me and {k: v for k, v in me["key"]["permissions"].items() if v != "none"}],
          [200, day(45), "tags", {"overview": "read"}])
    page.locator("tr:has(td.name:has-text('no scripts')) button:has-text('Revoke')").click()
    check("and revoked", ask(key)[0], 401)
    # Back to how the demo started, for whatever runs next.
    page.check("input[name=palette][value=fox]")
    page.check("input[name=theme][value=dark]")
    page.click("button:has-text('Save appearance')")
    browser.close()

print()
print("all passed" if fails == 0 else "%d failed" % fails)
sys.exit(1 if fails else 0)
