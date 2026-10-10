#!/usr/bin/env python3
"""Check, in a real browser, the page of a device that has a package whose
installation did not finish.

  browser-unfinished.py <portal address> <folder for pictures of the page>

Signs in to a portal started by tools/demo.sh as morgan. The demo's web-01
reports one such package, postfix, beside its ordinary updates. The check
reads what a person would see: the line at the top of that device's page
names the package with the state dpkg has it in and the command to run,
the command in the type of something to be typed and on one line; the
package is not in the list of updates and nothing offers it to install; the
page's sentence counts it apart from the updates; the spreadsheet of
devices counts it in a column of its own; and a device with no such package
says nothing of one. That a device with such a package is not counted as up
to date is held by the unit tests: web-01 has updates pending as well.
The page is photographed at desk and at phone width. It changes nothing.
Needs Playwright. tools/browser-test.sh runs it.
"""
import csv
import io
import sys

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
fails = 0

LINE = ("The installation of postfix 3.8.6-1build2 did not finish: dpkg has it as half-configured. "
        "On the machine, run dpkg --configure -a and read what it prints.")


def command(page):
    """The command in the line, as the browser laid it out: its text, how its
    white space is treated, whether it stands no higher than one line of its
    type, which the package's name beside it is, and whether all of it shows."""
    return page.evaluate("""() => {
        const line = Array.from(document.querySelectorAll('p.flash')).find(p => p.textContent.includes('did not finish'));
        const name = line.querySelector('code'), run = line.querySelector('code.keep');
        return [run.textContent, getComputedStyle(run).whiteSpace,
                run.getBoundingClientRect().height < 1.6 * name.getBoundingClientRect().height,
                run.scrollWidth <= run.clientWidth];
    }""")


def check(what, got, want):
    global fails
    if got == want:
        print("  ok    " + what)
    else:
        fails += 1
        print("  FAIL  %s: got %r, want %r" % (what, got, want))


def device(page, name):
    """Open the page of the device of that name from the list of devices."""
    page.goto(url + "/?q=" + name)
    page.locator("td.name a", has_text=name).first.click()
    page.wait_for_load_state("load")


def words(page):
    """What the page says, with every run of spaces and line ends as one space."""
    return " ".join(page.inner_text("body").split())


with sync_playwright() as p:
    browser = p.chromium.launch()
    context = browser.new_context(viewport={"width": 1440, "height": 900}, device_scale_factor=1)
    page = context.new_page()
    page.goto(url + "/login")
    page.fill("#name", "morgan")
    page.fill("#token", "demo-password-123")
    page.click("button.primary")
    page.wait_for_url(url + "/")

    print("1. the page of the device with the package")
    device(page, "web-01")
    said = [" ".join(t.split()) for t in page.locator("p.flash", has_text="did not finish").all_text_contents()]
    check("the line at the top names the package, its version, its state and the command, once", said, [LINE])
    check("the package's name is set apart as something to type", page.locator("p.flash code", has_text="postfix").count(), 1)
    check("the command is set apart the same way, whole, on one line", command(page), ["dpkg --configure -a", "nowrap", True, True])
    listed = page.locator("table.list td strong").all_text_contents()
    check("the list of updates has the device's updates", [n for n in ("openssl", "curl", "tzdata") if n in listed], ["openssl", "curl", "tzdata"])
    check("and does not have the package", "postfix" in listed, False)
    check("nothing offers the package to install", page.locator("input[name=item][value='apt|postfix']").count(), 0)
    text = words(page)
    check("the page's sentence counts it apart from the updates", "pending" in text and "The installation of 1 package did not finish." in text, True)
    check("no row of any list on the page names it", ["postfix" in u for u in page.locator("table.list tr").all_text_contents()].count(True), 0)
    check("the page fits", page.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth"), False)
    page.screenshot(path=out + "/unfinished-desk.png", full_page=True)
    address = page.url

    print("2. the same page on a phone")
    phone = browser.new_context(viewport={"width": 390, "height": 844}, device_scale_factor=2, is_mobile=True, has_touch=True,
                                storage_state=context.storage_state()).new_page()
    phone.goto(address)
    check("the line is there", [" ".join(t.split()) for t in phone.locator("p.flash", has_text="did not finish").all_text_contents()], [LINE])
    check("the command is whole, on one line", command(phone), ["dpkg --configure -a", "nowrap", True, True])
    check("the page fits", phone.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth"), False)
    phone.screenshot(path=out + "/unfinished-phone.png", full_page=True)

    print("3. the counts")
    sheet = list(csv.reader(io.StringIO(page.request.get(url + "/devices.csv").text())))
    column = sheet[0].index("packages not finished installing") if "packages not finished installing" in sheet[0] else -1
    check("the spreadsheet of devices has a column for it", column >= 0, True)
    if column >= 0:
        counts = {row[0]: row[column] for row in sheet[1:]}
        check("which says one for this device and none for every other", [counts.get("web-01"), sorted(set(v for k, v in counts.items() if k != "web-01"))], ["1", ["0"]])

    print("4. a device with no such package")
    device(page, "attic-nas")
    check("its page says nothing of an installation that did not finish", "did not finish" in words(page), False)
    device(page, "db-01")
    check("nor does the page of a device with updates pending and no such package", "did not finish" in words(page), False)
    browser.close()

print("all passed" if not fails else "%d failed" % fails)
sys.exit(1 if fails else 0)
