#!/usr/bin/env python3
"""Check, in a real browser, the pages that work on many things at once.

  browser-zz-many.py <portal address> <folder for pictures of the pages>

Against a portal started by tools/demo.sh, after tools/browser-z-pickers.py,
which added sixty devices called zz-rack-NN and thirty-five tags called
zz-site-NN: its name sorts it last for that reason, and
tools/browser-test.sh runs the checks in the order of their names.

morgan, an admin, ticks two devices on the Devices page and puts a tag on
them, checks all the devices a search leaves for updates with one press,
and opens the job form for two ticked devices. She makes tags in a group
and browses the Tags page by it, and reads the Overview page's count by
that group. She saves a narrowed page as a view, opens it again from its
chip, shares it and removes it. Each page is measured at a phone's width,
and the browser's console must stay free of errors.

The pictures go into <folder>/many. Needs Playwright.
tools/browser-test.sh runs it.
"""
import os
import sys

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
shots = os.path.join(out, "many")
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


def names(page):
    return page.eval_on_selector_all("table.list td.name a", "all => all.map(a => a.textContent.trim())")


with sync_playwright() as p:
    browser = p.chromium.launch()
    desk = browser.new_context(viewport={"width": 1440, "height": 900})
    page = sign_in(desk, "morgan", "demo-password-123")
    errors = []
    page.on("console", lambda m: errors.append(m.text) if m.type == "error" else None)
    page.on("pageerror", lambda e: errors.append(str(e)))

    print("1. a tag is put on two ticked devices")
    page.goto(url + "/?q=zz-rack-1")
    check("the search leaves ten devices, each with a box to tick", [len(names(page)), page.locator("input[name=device]").count()], [10, 10])
    page.check("input[aria-label='Choose zz-rack-12']")
    page.check("input[aria-label='Choose zz-rack-17']")
    tag = page.locator("[form=devicesdo][name=name]")
    if tag.evaluate("e => e.tagName") == "SELECT":
        tag.select_option("zz-site-03")
    else:
        tag.fill("zz-site-03")
    page.screenshot(path=os.path.join(shots, "devices.png"))
    page.click("button[value=tag-on]")
    page.wait_for_load_state()
    check("the page comes back to the same search", page.url, url + "/?q=zz-rack-1")
    page.goto(url + "/?tag=zz-site-03")
    check("the tag is on the two that were ticked and on nothing else", names(page), ["zz-rack-12", "zz-rack-17"])

    print("2. the tag is taken off all that match, without ticking any")
    page.check("input[name=every]")
    tag = page.locator("[form=devicesdo][name=name]")
    if tag.evaluate("e => e.tagName") == "SELECT":
        tag.select_option("zz-site-03")
    else:
        tag.fill("zz-site-03")
    page.click("button[value=tag-off]")
    page.wait_for_load_state()
    check("no device has the tag any more", ["No device matches." in page.locator("body").text_content(), len(names(page))], [True, 0])

    print("3. all that a search leaves are checked for updates as one job")
    page.goto(url + "/?q=zz-rack-2")
    page.check("input[name=every]")
    page.click("button[value=check]")
    page.wait_for_url(url + "/jobs/*")
    body = page.locator("body").text_content()
    check("the job is for the ten devices the search left", "Check 10 devices for updates" in body, True)
    check("it has a run for each of them", page.locator("details.run").count(), 10)
    page.screenshot(path=os.path.join(shots, "job.png"))

    print("4. the job form opens with the ticked devices in it")
    page.goto(url + "/?q=zz-rack-3")
    page.check("input[aria-label='Choose zz-rack-33']")
    page.check("input[aria-label='Choose zz-rack-34']")
    page.click("button[value=plan]")
    page.wait_for_load_state()
    chosen = page.eval_on_selector_all(".picker[data-name=device] .picker-chosen label", "all => all.map(l => l.textContent.trim())")
    check("it is the job form, with both chosen and nothing saved", [page.locator("form[action='/jobs']").count(), chosen], [1, ["zz-rack-33", "zz-rack-34"]])

    print("5. tags in a group")
    made = page.evaluate("""async () => {
        const c = (await (await fetch('/tags')).text()).match(/name="csrf" value="([0-9a-f]+)"/)[1];
        let n = 0;
        for (const name of ['zone:north', 'zone:south', 'zone:east']) {
            const r = await fetch('/tags', {method: 'POST', redirect: 'manual', headers: {'Content-Type': 'application/x-www-form-urlencoded'}, body: 'csrf=' + c + '&kind=manual&name=' + encodeURIComponent(name)});
            if (r.type === 'opaqueredirect' || r.ok) n++;
        }
        return n;
    }""")
    check("three tags with a colon in their names are made", made, 3)
    page.goto(url + "/tags")
    chip = page.locator("a.chip", has_text="zone")
    check("the Tags page has a chip for their group, with how many it holds", chip.first.text_content().split(), ["zone", "3"])
    chip.first.click()
    page.wait_for_load_state()
    check("the chip narrows the page to the group", page.eval_on_selector_all("table.list td.name .label", "all => all.map(l => l.textContent.trim())"), ["zone:east", "zone:north", "zone:south"])
    page.screenshot(path=os.path.join(shots, "tags.png"))

    print("6. the Overview page counts by the group")
    page.goto(url + "/")
    reporting = page.eval_on_selector_all("table.list tr", "rows => rows.filter(r => r.querySelector('.label') && /pending|up to date/.test(r.textContent) && r.querySelector('input[name=device]')).map(r => r.querySelector('td.name a').textContent.trim())")
    check("the demo has devices that report", len(reporting) >= 2, True)
    for name in reporting[:2]:
        page.check("input[aria-label='Choose %s']" % name)
    tag = page.locator("[form=devicesdo][name=name]")
    if tag.evaluate("e => e.tagName") == "SELECT":
        tag.select_option("zone:north")
    else:
        tag.fill("zone:north")
    page.click("button[value=tag-on]")
    page.wait_for_load_state()
    page.goto(url + "/overview?by=zone")
    row = page.locator("tr", has=page.locator("a", has_text="zone:north"))
    check("its table has the tag with the two devices it was put on", [row.count(), row.locator("td[data-label=Devices]").text_content() if row.count() else ""], [1, "2"])
    check("the tag's name leads to the tag, and its count to the devices counted",
          row.locator("td.name a, td[data-label=Devices] a").evaluate_all("all => all.map(a => a.getAttribute('href'))"), ["/?tag=zone%3anorth", "/?tag=zone%3anorth&of=state:reporting"])
    row.locator("td[data-label=Devices] a").click()
    page.wait_for_load_state()
    check("the count leads to those two devices", sorted(names(page)), sorted(reporting[:2]))
    page.goto(url + "/overview?by=zone")
    row.locator("td.name a").click()
    page.wait_for_load_state()
    check("and the name to every device that carries the tag", sorted(names(page)), sorted(reporting[:2]))
    page.goto(url + "/overview?by=zone")
    page.screenshot(path=os.path.join(shots, "overview.png"), full_page=True)
    print("7. a narrowed page is saved as a view")
    page.goto(url + "/")
    check("a page that shows everything offers no view to save", page.locator(".views").count(), 0)
    page.goto(url + "/?q=zz-rack-4")
    page.fill(".views input[name=name]", "Rack four")
    page.click(".views button")
    page.wait_for_load_state()
    chip = page.locator(".views a.chip", has_text="Rack four")
    check("saved, it is a chip above the page, marked as what the page shows", [page.url, chip.count(), "on" in (chip.get_attribute("class") or "")], [url + "/?q=zz-rack-4", 1, True])
    page.goto(url + "/")
    page.locator(".views a.chip", has_text="Rack four").click()
    page.wait_for_load_state()
    check("from the page not narrowed, the chip leads to the ten devices it was saved for", [page.url, len(names(page))], [url + "/?q=zz-rack-4", 10])
    page.screenshot(path=os.path.join(shots, "view.png"))
    page.goto(url + "/account")
    row = page.locator("tr", has=page.locator("a", has_text="Rack four"))
    check("the account page lists it as seen only by its owner", "only you" in row.text_content(), True)
    row.locator("button[value=share]").click()
    page.wait_for_load_state()
    row = page.locator("tr", has=page.locator("a", has_text="Rack four"))
    check("shared, it says who sees it", "everybody who can open that page" in row.text_content(), True)
    page.screenshot(path=os.path.join(shots, "account-views.png"), full_page=True)
    row.locator("button[value=remove]").click()
    page.wait_for_load_state()
    check("removed, it is gone from the account page and from the Devices page",
          [page.locator("tr", has=page.locator("a", has_text="Rack four")).count(), page.goto(url + "/?q=zz-rack-4") and page.locator(".views a.chip").count()], [0, 0])
    check("the browser reported no error on any of these pages", errors, [])

    print("8. at a phone's width")
    narrow = browser.new_context(viewport={"width": 390, "height": 844}, device_scale_factor=2)
    page = sign_in(narrow, "morgan", "demo-password-123")
    for name, path in [("devices", "/?q=zz-rack-1"), ("tags", "/tags?group=zone"), ("overview", "/overview?by=zone"), ("jobs", "/jobs")]:
        page.goto(url + path)
        check("the %s page fits" % name, overflows(page), False)
        page.screenshot(path=os.path.join(shots, "narrow-%s.png" % name), full_page=True)
    browser.close()

print()
print("all passed" if fails == 0 else "%d failed" % fails)
sys.exit(1 if fails else 0)
