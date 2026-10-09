#!/usr/bin/env python3
"""Check the pickers of the job form in a real browser.

  browser-z-pickers.py <portal address> <folder for pictures of the pages>

Against a portal started by tools/demo.sh. A picker appears only when a
list is too long to show whole, so this first adds sixty devices and
thirty-five tags to the demo portal, which is why its name sorts it after
the other checks: they count what the demo holds, and tools/browser-test.sh
runs the checks in the order of their names.

morgan, an admin, then makes a job the way a person would: types part of a
device's name and sees the matches arrive without the page being loaded
again, ticks two, unticks one, asks for more, searches with the Enter key,
picks a tag, and saves. The job that results has what was chosen. She makes
an API key for one device the same way, from her account page. The same
is done with scripts turned off, where the Search button shows the form
again with the matches and nothing typed is lost, and the form is measured
at a phone's width. The browser's console must stay free of errors, which
is where a script the page's content policy refused would be reported.

The pictures go into <folder>/pickers. Needs Playwright.
tools/browser-test.sh runs it.
"""
import os
import sys

from playwright.sync_api import expect, sync_playwright

url, out = sys.argv[1:3]
shots = os.path.join(out, "pickers")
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


def labels(page, selector):
    return page.eval_on_selector_all(selector + " label", "all => all.map(l => l.textContent.trim())")


def overflows(page):
    return page.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth")


DEVICES = '.picker[data-name="device"]'
TAGS = '.picker[data-name="tag"]'

with sync_playwright() as p:
    browser = p.chromium.launch()
    desk = browser.new_context(viewport={"width": 1440, "height": 900})
    page = sign_in(desk, "morgan", "demo-password-123")
    errors = []
    page.on("console", lambda m: errors.append(m.text) if m.type == "error" else None)
    page.on("pageerror", lambda e: errors.append(str(e)))

    print("1. sixty devices and thirty-five tags are added")
    made = page.evaluate("""async () => {
        const csrf = async (path) => (await (await fetch(path)).text()).match(/name="csrf" value="([0-9a-f]+)"/)[1];
        let devices = 0, tags = 0;
        for (let i = 0; i < 60; i++) {
            const add = await fetch('/add', {method: 'POST', headers: {'Content-Type': 'application/x-www-form-urlencoded'}, body: 'csrf=' + await csrf('/add')});
            const token = (await add.text()).match(/data-token="([0-9a-f]+)"/)[1];
            const r = await fetch('/api/v1/enroll', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({token: token, hostname: 'zz-rack-' + String(i).padStart(2, '0')})});
            if (r.ok) devices++;
        }
        const c = await csrf('/tags');
        for (let i = 0; i < 35; i++) {
            const r = await fetch('/tags', {method: 'POST', redirect: 'manual', headers: {'Content-Type': 'application/x-www-form-urlencoded'}, body: 'csrf=' + c + '&kind=manual&name=zz-site-' + String(i).padStart(2, '0')});
            if (r.type === 'opaqueredirect' || r.ok) tags++;
        }
        return [devices, tags];
    }""")
    check("they were made", made, [60, 35])

    print("2. the job form, with scripts")
    page.goto(url + "/jobs/new")
    check("the devices are in a picker that the script has taken over", page.locator(DEVICES + ".live").count(), 1)
    check("so are the tags, twice", page.locator('.picker.live[data-kind="tags"]').count(), 2)
    check("its Search button is not shown, since typing searches", page.locator(DEVICES + " .picker-search button").is_visible(), False)
    check("nothing is chosen yet", page.locator(DEVICES + " .picker-count").text_content().startswith("0 chosen of "), True)
    check("the matches are in a pane that scrolls rather than a page that grows",
          page.locator(DEVICES + " .picker-found").evaluate("e => getComputedStyle(e).overflowY + ' ' + (e.clientHeight <= 220)"), "auto true")
    page.screenshot(path=os.path.join(shots, "form.png"))
    page.fill(DEVICES + " .picker-search input[type=text]", "ZZ-RACK-3")
    expect(page.locator(DEVICES + " .picker-found label")).to_have_count(10)
    check("typing part of a name brings the ten that match, whatever the case", labels(page, DEVICES + " .picker-found"), ["zz-rack-%d" % n for n in range(30, 40)])
    check("the page was not loaded again", page.url, url + "/jobs/new")
    check("it says how many match", page.locator(DEVICES + " .picker-said").text_content(), "10 match.")
    page.check(DEVICES + " .picker-found label:has-text('zz-rack-31') input")
    page.check(DEVICES + " .picker-found label:has-text('zz-rack-38') input")
    check("the two that were ticked moved up among the chosen", labels(page, DEVICES + " .picker-chosen"), ["zz-rack-31", "zz-rack-38"])
    check("and are counted", page.locator(DEVICES + " .picker-count").text_content().startswith("2 chosen of "), True)
    check("they are no longer among the matches", len(labels(page, DEVICES + " .picker-found")), 8)
    # A click and not uncheck(): the box leaves the page the moment it is unticked.
    page.click(DEVICES + " .picker-chosen label:has-text('zz-rack-38') input")
    expect(page.locator(DEVICES + " .picker-found label")).to_have_count(9)
    check("unticking one takes it out of the chosen", labels(page, DEVICES + " .picker-chosen"), ["zz-rack-31"])
    check("and it can be found again", "zz-rack-38" in labels(page, DEVICES + " .picker-found"), True)
    page.screenshot(path=os.path.join(shots, "chosen.png"))

    page.fill(DEVICES + " .picker-search input[type=text]", "")
    # Fifty to a page, less the one of them that is already chosen.
    expect(page.locator(DEVICES + " .picker-found label")).to_have_count(49)
    check("with nothing typed, the first fifty are offered and more can be asked for", page.locator(DEVICES + " .picker-more").is_visible(), True)
    page.click(DEVICES + " .picker-more")
    expect(page.locator(DEVICES + " .picker-found label").nth(49)).to_be_attached()
    check("asking for more adds to them", len(labels(page, DEVICES + " .picker-found")) > 49, True)
    page.fill(DEVICES + " .picker-search input[type=text]", "zz-rack-07")
    page.press(DEVICES + " .picker-search input[type=text]", "Enter")
    expect(page.locator(DEVICES + " .picker-found label")).to_have_count(1)
    check("Enter in the box searches and does not send the form", page.url, url + "/jobs/new")
    page.locator(DEVICES + " .picker-found label input").first.focus()
    page.keyboard.press("Space")
    check("a match is ticked from the keyboard", labels(page, DEVICES + " .picker-chosen"), ["zz-rack-31", "zz-rack-07"])

    page.fill(TAGS + " .picker-search input[type=text]", "zz-site-1")
    expect(page.locator(TAGS + " .picker-found label")).to_have_count(10)
    page.check(TAGS + " .picker-found label:has-text('zz-site-14') input")
    check("a tag is chosen the same way", labels(page, TAGS + " .picker-chosen"), ["zz-site-14"])
    page.fill("#title", "Picked with a script")
    page.check("input[name=mode][value=none]")
    page.click("form[action='/jobs'] button.primary")
    page.wait_for_url(url + "/jobs/*")
    body = page.locator("body").text_content()
    check("the job was saved with the devices and the tag that were chosen", ["zz-rack-31" in body, "zz-rack-07" in body, "zz-site-14" in body, "zz-rack-38" in body], [True, True, True, False])
    check("the browser reported no error, which a refused script would have been", errors, [])

    print("3. the same form with scripts turned off")
    plain = browser.new_context(viewport={"width": 1440, "height": 900}, java_script_enabled=False)
    page = sign_in(plain, "morgan", "demo-password-123")
    page.goto(url + "/jobs/new")
    check("the picker is there and nothing has taken it over", [page.locator(DEVICES).count(), page.locator(DEVICES + ".live").count()], [1, 0])
    check("its Search button is shown", page.locator(DEVICES + " .picker-search button").is_visible(), True)
    page.fill("#title", "Picked without a script")
    page.fill(DEVICES + " .picker-search input[type=text]", "zz-rack-2")
    page.click(DEVICES + " .picker-search button")
    page.wait_for_load_state()
    check("Search shows the form again with the ten that match", labels(page, DEVICES + " .picker-found"), ["zz-rack-%d" % n for n in range(20, 30)])
    check("and what was typed is still there", page.input_value("#title"), "Picked without a script")
    page.check(DEVICES + " .picker-found label:has-text('zz-rack-24') input")
    page.fill(DEVICES + " .picker-search input[type=text]", "zz-rack-05")
    page.press(DEVICES + " .picker-search input[type=text]", "Enter")
    page.wait_for_load_state()
    check("Enter in the box searches too, and keeps what was ticked", [labels(page, DEVICES + " .picker-chosen"), labels(page, DEVICES + " .picker-found")], [["zz-rack-24"], ["zz-rack-05"]])
    page.check(DEVICES + " .picker-found label:has-text('zz-rack-05') input")
    page.check("input[name=mode][value=none]")
    page.screenshot(path=os.path.join(shots, "plain.png"))
    page.click("form[action='/jobs'] button.primary")
    page.wait_for_url(url + "/jobs/*")
    body = page.locator("body").text_content()
    check("the job was saved with both", ["zz-rack-24" in body, "zz-rack-05" in body], [True, True])

    print("4. the form that makes an API key")
    KEYFORM = "form[action='/account/keys'] "
    page = desk.new_page()
    page.on("console", lambda m: errors.append(m.text) if m.type == "error" else None)
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.goto(url + "/account")
    check("its devices are in a picker the script has taken over", page.locator(KEYFORM + DEVICES + ".live").count(), 1)
    page.fill("#label", "picked with a script")
    page.check(KEYFORM + "input[name=where][value=chosen]")
    page.fill(KEYFORM + DEVICES + " .picker-search input[type=text]", "zz-rack-4")
    expect(page.locator(KEYFORM + DEVICES + " .picker-found label")).to_have_count(10)
    page.check(KEYFORM + DEVICES + " .picker-found label:has-text('zz-rack-42') input")
    page.select_option("#p_devices", "read")
    page.click(KEYFORM + "button.primary")
    page.wait_for_load_state()
    body = page.locator("body").text_content()
    check("a key is made for the device that was picked", ["Your key is made." in body, "zz-rack-42" in body], [True, True])
    check("the browser reported no error on this page either", errors, [])

    page = plain.new_page()
    page.goto(url + "/account")
    page.fill("#label", "picked without a script")
    page.check(KEYFORM + "input[name=where][value=chosen]")
    page.select_option("#p_devices", "read")
    page.fill(KEYFORM + DEVICES + " .picker-search input[type=text]", "zz-rack-5")
    page.click(KEYFORM + DEVICES + " .picker-search button")
    page.wait_for_load_state()
    check("without scripts, Search shows the page again with the ten that match", labels(page, KEYFORM + DEVICES + " .picker-found"), ["zz-rack-%d" % n for n in range(50, 60)])
    check("and the form still holds its name, which devices and the permission that was set",
          [page.input_value("#label"), page.is_checked(KEYFORM + "input[name=where][value=chosen]"), page.input_value("#p_devices")], ["picked without a script", True, "read"])
    page.check(KEYFORM + DEVICES + " .picker-found label:has-text('zz-rack-55') input")
    page.click(KEYFORM + "button.primary")
    page.wait_for_load_state()
    body = page.locator("body").text_content()
    check("the key is made for the device that was picked", ["Your key is made." in body, "zz-rack-55" in body], [True, True])

    print("5. a device's own tags")
    TAGFORM = "form[action$='/tags'] "
    page = desk.new_page()
    page.on("console", lambda m: errors.append(m.text) if m.type == "error" else None)
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.goto(url + "/")
    device = page.evaluate("async () => (await (await fetch('/pick/devices?q=zz-rack-09')).json()).items[0].id")
    page.goto(url + "/devices/" + device)
    check("the tags are in a picker the script has taken over", page.locator(TAGFORM + TAGS + ".live").count(), 1)
    check("the device has none yet", page.locator(TAGFORM + TAGS + " .picker-count").text_content().startswith("0 chosen of "), True)
    page.fill(TAGFORM + TAGS + " .picker-search input[type=text]", "zz-site-2")
    expect(page.locator(TAGFORM + TAGS + " .picker-found label")).to_have_count(10)
    check("typing brings the ten manual tags that match", labels(page, TAGFORM + TAGS + " .picker-found"), ["zz-site-%d" % n for n in range(20, 30)])
    page.check(TAGFORM + TAGS + " .picker-found label:has-text('zz-site-23') input")
    page.click(TAGFORM + "button:has-text('Save tags')")
    page.wait_for_load_state()
    check("the tag that was picked is saved, and is the one chosen when the page comes back",
          [labels(page, TAGFORM + TAGS + " .picker-chosen"), page.url], [["zz-site-23"], url + "/devices/" + device])
    check("the browser reported no error on a device's page", errors, [])

    page = plain.new_page()
    page.goto(url + "/devices/" + device)
    page.fill(TAGFORM + TAGS + " .picker-search input[type=text]", "zz-site-3")
    page.click(TAGFORM + TAGS + " .picker-search button")
    page.wait_for_load_state()
    check("without scripts, Search shows the page again with the matches, and keeps the tag it has",
          [labels(page, TAGFORM + TAGS + " .picker-chosen"), labels(page, TAGFORM + TAGS + " .picker-found")], [["zz-site-23"], ["zz-site-%d" % n for n in range(30, 35)]])
    page.check(TAGFORM + TAGS + " .picker-found label:has-text('zz-site-31') input")
    page.uncheck(TAGFORM + TAGS + " .picker-chosen label:has-text('zz-site-23') input")
    page.click(TAGFORM + "button:has-text('Save tags')")
    page.wait_for_load_state()
    check("saving then puts on the tag that was ticked and takes off the one that was unticked", labels(page, TAGFORM + TAGS + " .picker-chosen"), ["zz-site-31"])
    page.screenshot(path=os.path.join(shots, "device-tags.png"))

    print("6. at a phone's width")
    narrow = browser.new_context(viewport={"width": 390, "height": 844}, device_scale_factor=2)
    page = sign_in(narrow, "morgan", "demo-password-123")
    page.goto(url + "/jobs/new")
    page.fill(DEVICES + " .picker-search input[type=text]", "zz-rack-1")
    expect(page.locator(DEVICES + " .picker-found label")).to_have_count(10)
    check("the form with its pickers fits", overflows(page), False)
    page.screenshot(path=os.path.join(shots, "narrow.png"), full_page=True)
    browser.close()

print()
print("all passed" if fails == 0 else "%d failed" % fails)
sys.exit(1 if fails else 0)
