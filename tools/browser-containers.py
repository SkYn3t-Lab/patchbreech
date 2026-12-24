#!/usr/bin/env python3
"""Check the Containers page in a real browser.

  browser-containers.py <portal address> <folder for pictures of the pages>

Against a portal started by tools/demo.sh, whose made-up devices run six
containers between them: sam, a viewer, opens the page from the menu, uses
each filter the way a person would (the systems, those that could not be
read, a device, a piece of text, a package's name), opens one container and
filters its packages, downloads the spreadsheet and comes back in from a
device's own page. The same is then done at a phone's width and with
scripts turned off, and the words of the page are measured against their
backgrounds in each of the ten palettes, dark and light. Nothing in the
portal is changed.

The pictures go into <folder>/containers. Needs Playwright.
tools/browser-test.sh runs it.
"""
import os
import sys

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
shots = os.path.join(out, "containers")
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


def names(page):
    """The containers on the page, each as its device and its name."""
    return page.eval_on_selector_all(
        "table.list tbody tr", "all => all.map(r => r.querySelector('td[data-label=On]').textContent.trim() + '/' + r.querySelector('td.name').textContent.trim())")


def overflows(page):
    return page.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth")


def hidden_words(page):
    """Cells of the list whose words run out of them, which is how a table
    that does not fit a narrow page shows."""
    return page.eval_on_selector_all("table.list td", "all => all.filter(c => c.scrollWidth > c.clientWidth + 1).map(c => c.textContent.trim().slice(0, 40))")


EVERY = ["dev-arch/backup", "dev-arch/cache", "dev-arch/db", "web-01/metrics", "web-01/paste", "web-01/proxy"]

# The least contrast between the words of the page and what they stand on,
# for each kind of thing on it, with see-through backgrounds laid over what
# is under them.
CONTRAST = """(kinds) => {
    const parse = c => {
        const m = c.match(/^rgba?\\(([^)]+)\\)$/);
        if (!m) return null;
        const p = m[1].split(',').map(parseFloat);
        return {r: p[0], g: p[1], b: p[2], a: p.length > 3 ? p[3] : 1};
    };
    const over = (top, under) => ({r: top.r * top.a + under.r * (1 - top.a), g: top.g * top.a + under.g * (1 - top.a), b: top.b * top.a + under.b * (1 - top.a), a: 1});
    const ground = e => {
        const stack = [];
        for (let n = e; n; n = n.parentElement) {
            const c = parse(getComputedStyle(n).backgroundColor);
            if (!c) return null;
            stack.push(c);
            if (c.a === 1) break;
        }
        let g = {r: 255, g: 255, b: 255, a: 1};
        for (let i = stack.length - 1; i >= 0; i--) g = over(stack[i], g);
        return g;
    };
    const light = c => {
        const f = v => { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); };
        return 0.2126 * f(c.r) + 0.7152 * f(c.g) + 0.0722 * f(c.b);
    };
    const found = {};
    for (const kind of kinds) {
        let least = null;
        for (const e of document.querySelectorAll(kind)) {
            if (e.offsetParent === null) continue;
            const under = ground(e), words = parse(getComputedStyle(e).color);
            if (!under || !words) { least = -1; break; }
            const a = light(over(words, under)), b = light(under);
            const ratio = (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
            if (least === null || ratio < least) least = ratio;
        }
        found[kind] = least;
    }
    return found;
}"""

KINDS = ["h1", ".sub", ".hint", "table.list th", "table.list td.name a", "table.list td[data-label=On] a", "table.list td .mono", "table.list td[data-label='Built on']",
         "table.list td .meta", "table.list td .label:not(.warn)", "table.list td .label.warn", "table.list td .count", ".chip:not(.on)", ".chip.on", ".search select", ".search input", "nav.menu a[aria-current=page]"]

with sync_playwright() as p:
    browser = p.chromium.launch()
    faults = []

    def watched(page):
        page.on("console", lambda m: faults.append(m.text) if m.type == "error" else None)
        page.on("pageerror", lambda e: faults.append(str(e)))
        return page

    print("1. a viewer opens the page from the menu")
    desk = browser.new_context(viewport={"width": 1440, "height": 900}, accept_downloads=True)
    page = watched(sign_in(desk, "sam", "demo-password-123"))
    page.click("nav.menu a:has-text('Inventory')")
    page.click("nav.tabs a:has-text('Containers')")
    page.wait_for_url(url + "/containers")
    check("the page is the Containers page", page.text_content("h1"), "Containers")
    check("the menu marks the part it belongs to, and the tabs mark the page",
          [page.text_content("nav.menu a[aria-current=page]"), page.text_content("nav.tabs a[aria-current=page]"),
           page.eval_on_selector_all("nav.tabs a", "all => all.map(a => a.textContent.trim())")],
          ["Inventory", "Containers", ["Assets", "Software", "Containers", "End of support", "Software rules"]])
    check("every container of both devices, by device and then by name", names(page), EVERY)
    check("the heading counts them", page.text_content(".heading .count"), "6")
    check("the totals say what was read and what was not", "6 containers on 2 devices, 31 packages inside them, and 3 that could not be read" in page.text_content(".sub"), True)
    row = page.locator("table.list tbody tr:has(td.name:has-text('proxy'))")
    check("a container's image", row.locator("td[data-label=Image]").text_content().strip(), "nginx:alpine")
    check("what it is built on, and the version", " ".join(row.locator("td[data-label='Built on']").text_content().split()), "Alpine Linux v3.21 version 3.21.3")
    check("how many packages are inside", row.locator("td[data-label=Packages] .count").text_content(), "11")
    check("when it was read", row.locator("td[data-label=Read]").text_content().strip() != "", True)
    bare = page.locator("table.list tbody tr:has(td.name:has-text('paste'))")
    check("one that could not be read says so", bare.locator(".label").text_content(), "no shell")
    check("and says why, in words on the page", "There is no shell in this container" in bare.locator("td[data-label=Packages] .meta").text_content(), True)
    check("the page is no wider than the window", overflows(page), False)
    page.screenshot(path=shots + "/containers-desk.png", full_page=True)

    print("2. the filters")
    page.click(".chip:has-text('Alpine Linux v3.21')")
    check("by system", names(page), ["dev-arch/cache", "web-01/proxy"])
    check("the chosen system is marked", page.locator(".chip.on").first.text_content().split()[0], "Alpine")
    page.click(".chip:has-text('every system')")
    page.click(".chip:has-text('could not be read')")
    check("those that could not be read", names(page), ["dev-arch/backup", "web-01/metrics", "web-01/paste"])
    page.click(".chip:has-text('not known')")
    check("and of those, the ones built on nothing known", names(page), ["dev-arch/backup", "web-01/paste"])
    paused = page.locator("table.list tbody tr:has(td.name:has-text('backup'))")
    check("one that was paused says so, marked as needing a look", [paused.locator(".label.warn").text_content(), "The container is paused" in paused.text_content()], ["not read", True])
    page.goto(url + "/containers")
    page.select_option("select[name=device]", label="web-01 (3)")
    page.click("form.search button")
    check("by device", names(page), ["web-01/metrics", "web-01/paste", "web-01/proxy"])
    check("the page then says whose they are", "The containers running on web-01" in page.text_content(".sub"), True)
    page.fill("input[name=q]", "nginx")
    page.press("input[name=q]", "Enter")
    check("by device and a piece of text", names(page), ["web-01/proxy"])
    check("the device is still chosen", page.eval_on_selector("select[name=device]", "s => s.selectedOptions[0].textContent"), "web-01 (3)")
    page.select_option("select[name=device]", value="")
    page.fill("input[name=q]", "LibSSL")
    page.click("form.search button")
    check("by the name of a package inside, in any case", names(page), ["dev-arch/cache", "dev-arch/db", "web-01/proxy"])
    check("and the row names the package and its version", "has libssl3 3.0.15-1~deb12u1" in page.locator("table.list tbody tr:has(td.name:has-text('db'))").text_content(), True)
    page.fill("input[name=q]", "no such thing")
    page.click("form.search button")
    check("a search that finds nothing says so", "Nothing matches." in page.text_content(".box"), True)

    print("3. one container")
    page.goto(url + "/containers")
    page.click("td.name a:has-text('db')")
    check("its page is headed by its name", page.text_content("h1"), "db")
    check("it lists the packages inside", page.locator("table.list tbody tr").count(), 13)
    check("by name", page.locator("table.list tbody tr strong").first.text_content(), "base-files")
    check("with the image and what it is built on", [("postgres:17" in page.text_content(".about")), ("Debian GNU/Linux 12 (bookworm)" in page.text_content(".about"))], [True, True])
    page.fill("input[name=q]", "postgresql")
    page.click("form.search button")
    check("its packages are filtered by name", page.locator("table.list tbody tr").count(), 3)
    page.click("text=Show all 13")
    check("and all shown again", page.locator("table.list tbody tr").count(), 13)
    check("the page is no wider than the window", overflows(page), False)
    page.screenshot(path=shots + "/container-desk.png", full_page=True)
    with page.expect_download() as got:
        page.click("a.button:has-text('spreadsheet')")
    sheet = open(got.value.path(), encoding="utf-8").read().splitlines()
    check("its spreadsheet has a line for each package", len(sheet), 14)
    check("under the names of the columns", sheet[0], "device,container,container id,image,image id,system,system version,reading,note,read at,packages,kind,package,package version,newer version,security,fixes")
    page.click(".crumbs a:has-text('dev-arch')")
    check("the way back leads to its device's containers", names(page), ["dev-arch/backup", "dev-arch/cache", "dev-arch/db"])
    page.goto(url + "/containers")
    page.click("td.name a:has-text('paste')")
    check("the page of one that could not be read says so and why", "Its packages are not listed: no shell." in page.text_content(".flash"), True)
    page.goto(url + "/containers")
    with page.expect_download() as got:
        page.click("a.button:has-text('spreadsheet')")
    check("the spreadsheet of everything: each package, and a line for each container with none", len(open(got.value.path(), encoding="utf-8").read().splitlines()), 1 + 1 + 7 + 13 + 1 + 1 + 11)

    print("4. from a device's own page")
    page.goto(url + "/")
    page.click("a[href^='/devices/']:has-text('web-01')")
    check("the device's page says how many run and how many were not read", " ".join(page.locator(".about div:has(h2:has-text('Containers')) .hint").text_content().split()), "3 running at the last report, 2 of them not read")
    page.click("text=3 running at the last report")
    check("and leads to them", names(page), ["web-01/metrics", "web-01/paste", "web-01/proxy"])
    page.goto(url + "/")
    page.click("a[href^='/devices/']:has-text('db-01')")
    check("a device that reports no containers has no such part", page.locator(".about h2:has-text('Containers')").count(), 0)

    print("5. at a phone's width")
    narrow = browser.new_context(viewport={"width": 390, "height": 844}, device_scale_factor=2)
    phone = watched(sign_in(narrow, "sam", "demo-password-123"))
    phone.goto(url + "/containers")
    check("every container is there", names(phone), EVERY)
    check("the page is no wider than the phone", overflows(phone), False)
    check("no words run out of their place", hidden_words(phone), [])
    check("the form is all on the page", phone.evaluate("(() => { const r = document.querySelector('form.search').getBoundingClientRect(); return r.left >= 0 && r.right <= window.innerWidth; })()"), True)
    phone.screenshot(path=shots + "/containers-phone.png", full_page=True)
    phone.select_option("select[name=device]", label="dev-arch (3)")
    phone.fill("input[name=q]", "redis")
    phone.click("form.search button")
    check("the filters work there", names(phone), ["dev-arch/cache"])
    phone.click("td.name a:has-text('cache')")
    check("one container opens", phone.text_content("h1"), "cache")
    check("and is no wider than the phone", overflows(phone), False)
    check("with no words run out of their place", hidden_words(phone), [])
    phone.screenshot(path=shots + "/container-phone.png", full_page=True)

    print("6. with scripts turned off")
    plain = browser.new_context(viewport={"width": 1440, "height": 900}, java_script_enabled=False)
    off = sign_in(plain, "sam", "demo-password-123")
    off.click("nav.menu a:has-text('Inventory')")
    off.click("nav.tabs a:has-text('Containers')")
    check("the page lists every container", off.locator("table.list tbody tr td.name").all_text_contents(), ["backup", "cache", "db", "metrics", "paste", "proxy"])
    off.click(".chip:has-text('could not be read')")
    check("a filter that is a link works", off.locator("table.list tbody tr td.name").all_text_contents(), ["backup", "metrics", "paste"])
    off.goto(url + "/containers")
    off.select_option("select[name=device]", label="dev-arch (3)")
    off.fill("input[name=q]", "tzdata")
    off.click("form.search button")
    check("the form works", off.locator("table.list tbody tr td.name").all_text_contents(), ["cache", "db"])
    off.click("td.name a:has-text('db')")
    off.fill("input[name=q]", "ssl")
    off.click("form.search button")
    check("one container opens, and its packages are filtered", off.locator("table.list tbody tr strong").all_text_contents(), ["libssl3", "openssl"])

    print("7. the words of the page in every palette, dark and light")
    still = browser.new_context(viewport={"width": 1440, "height": 900}, reduced_motion="reduce")
    seen = watched(sign_in(still, "sam", "demo-password-123"))
    seen.goto(url + "/account")
    palettes = seen.eval_on_selector_all("input[name=palette]", "all => all.map(e => e.value)")
    check("there are ten palettes", len(palettes), 10)
    seen.goto(url + "/containers")
    for palette in palettes:
        for version in ("dark", "light"):
            # Drawn as the account page would have it drawn, without changing the account.
            seen.evaluate("([palette, version]) => { const h = document.documentElement; h.dataset.palette = palette; if (version == 'light') h.dataset.theme = 'light'; else delete h.dataset.theme; }", [palette, version])
            found = seen.evaluate(CONTRAST, KINDS)
            weak = sorted("%s at %s" % (kind, "nothing to measure" if ratio is None else "%.2f" % ratio) for kind, ratio in found.items() if ratio is None or ratio < 4.5)
            check("%s %s: every kind of words on the page stands out at 4.5 to 1 or better" % (palette, version), weak, [])
            if palette in (palettes[0], palettes[-1]):
                seen.screenshot(path="%s/containers-%s-%s.png" % (shots, palette, version), full_page=True)

    check("no page reported a fault of its own", faults, [])
    browser.close()

print()
print("all passed" if fails == 0 else "%d failed" % fails)
sys.exit(1 if fails else 0)
