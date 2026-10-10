#!/usr/bin/env python3
"""Check the Dashboard page in a real browser.

  browser-dashboards.py <portal address> <folder for pictures of the page>

Against a portal started by tools/demo.sh, which gives its database 120
made-up days before today: sam, a viewer, opens the page from the menu,
reads each chart, chooses each length of time and each group of tags, and
downloads the spreadsheet. The same is then looked at with a phone's width
and with scripts turned off, and the words and the lines of the page are
measured against what they stand on in each of the ten palettes, dark and
light. Nothing in the portal is changed.

The pictures go into <folder>/dashboard. Needs Playwright.
tools/browser-test.sh runs it.
"""
import csv
import os
import sys

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
shots = os.path.join(out, "dashboard")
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


def stretches(page, box, kind):
    """How many unbroken stretches a line of one kind is drawn in."""
    return page.locator("#%s svg polyline.line.%s" % (box, kind)).count()


# Whether everything a chart draws lies within its drawing, and whether any
# of it is drawn with a number that is none.
DRAWN = """() => {
    const bad = [];
    for (const svg of document.querySelectorAll('.chart svg, svg.spark')) {
        const box = svg.viewBox.baseVal;
        for (const e of svg.querySelectorAll('polyline, circle, rect')) {
            const b = e.getBBox();
            if (![b.x, b.y, b.width, b.height].every(Number.isFinite) || b.x < box.x - 0.5 || b.y < box.y - 0.5 || b.x + b.width > box.x + box.width + 0.5 || b.y + b.height > box.y + box.height + 0.5)
                bad.push(e.tagName + ' ' + e.getAttribute('class') + ' at ' + [b.x, b.y, b.width, b.height].map(v => Math.round(v)).join(','));
        }
    }
    return bad;
}"""

# The least contrast of each kind of thing on the page with what it stands
# on: words by their color, and what a chart draws by its stroke or its
# fill. See-through backgrounds are laid over what is under them.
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
            if (n instanceof SVGElement) continue;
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
    for (const [kind, by] of kinds) {
        let least = null;
        for (const e of document.querySelectorAll(kind)) {
            const style = getComputedStyle(e);
            const under = ground(e), paint = parse(by == 'words' ? style.color : by == 'stroke' ? style.stroke : style.fill);
            if (!under || !paint) { least = -1; break; }
            const a = light(over(paint, under)), b = light(under);
            const ratio = (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
            if (least === null || ratio < least) least = ratio;
        }
        found[kind] = least;
    }
    return found;
}"""

# Words are held to 4.5 to 1. What a chart draws is held to 3 to 1, which is
# what is asked of a drawing a person has to make out.
WORDS = [["h1", "words"], [".part-head .meta", "words"], [".hint", "words"], [".box > header", "words"], ["table.list th", "words"], ["table.list td.name", "words"],
         ["table.list td .meta", "words"], ["table.list td .label.ok", "words"], [".chip:not(.on)", "words"], [".chip.on", "words"], [".tile strong", "words"], [".tile span", "words"],
         ["figcaption .series", "words"], ["figcaption .series strong", "words"], [".chart text.axis", "fill"], ["nav.menu a[aria-current=page]", "words"]]
DRAWINGS = [[".chart .line.ok", "stroke"], [".chart .line.second", "stroke"], [".chart .line.danger", "stroke"], [".chart .line.plain", "stroke"],
            [".chart .bar.ok", "fill"], [".chart .bar.danger", "fill"], [".chart .bar.second", "fill"], [".spark .line", "stroke"]]

with sync_playwright() as p:
    browser = p.chromium.launch()
    faults = []

    def watched(page):
        page.on("console", lambda m: faults.append(m.text) if m.type == "error" else None)
        page.on("pageerror", lambda e: faults.append(str(e)))
        return page

    context = browser.new_context(viewport={"width": 1440, "height": 900}, accept_downloads=True)
    page = watched(sign_in(context, "sam", "demo-password-123"))

    print("1. the page, from the menu")
    check("the menu begins with it, and has neither of the two pages it was", page.locator("nav.menu a").all_text_contents()[:2], ["Dashboard", "Devices"])
    page.click("nav.menu a:has-text('Dashboard')")
    page.wait_for_url(url + "/dashboard")
    check("its heading", page.locator("h1").text_content(), "Dashboard")
    check("it is one page, with no tabs", page.locator("nav.tabs").count(), 0)
    check("its parts, in their order", page.locator("section.part h2").all_text_contents(), ["Now", "Over time", "What is pending", "By tag"])
    check("the sections it has", page.locator(".box > header").evaluate_all("all => all.map(h => h.firstChild.textContent.trim())"),
          ["Patched over time", "Exposure", "Pending over time", "The fleet", "Time to patch", "Work done",
           "Pending by kind of update", "By system", "Most pending", "The tags of the group ring"])
    check("the counts of how things stand", page.locator("#now > .tiles .tile").count(), 8)
    check("the count of devices agrees with the latest day of the chart of the fleet",
          page.locator("#now > .tiles .tile strong").first.text_content(), page.locator("#fleet figcaption .series strong").first.text_content())
    check("the length of time says what it is for", "for the charts" in page.locator("#over-time .part-head .meta").text_content(), True)
    check("the charts it draws", page.locator(".chart svg").count(), 5)
    check("30 days is the length chosen", page.locator(".ranges .chip.on").all_text_contents(), ["30 days"])
    check("nothing is drawn outside its chart", page.evaluate(DRAWN), [])
    check("every chart says in words what it shows", page.locator(".chart svg").evaluate_all("all => all.filter(s => !(s.getAttribute('aria-label') || '').includes('each day')).length"), 0)
    check("every line says its latest value", page.locator("#patched figcaption .series strong").count(), 2)
    check("thirty days back the made-up past has no day nobody counted", [stretches(page, "patched", "ok"), stretches(page, "patched", "second")], [1, 1])
    check("the classes of update that left a list", page.locator("#time-to-patch tbody td.name").all_text_contents(),
          ["Critical security fixes", "Important security fixes", "Moderate security fixes", "Security fixes without a rating", "Updates that are no security fix"])
    check("each with every length of wait", page.locator("#time-to-patch thead th").all_text_contents(),
          ["Left a device's list within", "All", "1 day", "3 days", "7 days", "14 days", "30 days", "90 days", "longer", "Mean days", "Longest", "In a week"])
    check("no table is wider than its box", page.locator(".box").evaluate_all("all => all.filter(b => [...b.querySelectorAll('table')].some(t => t.getBoundingClientRect().right > b.getBoundingClientRect().right + 1)).map(b => b.id)"), [])
    counts = page.locator("#time-to-patch tbody tr").evaluate_all(
        "all => all.map(r => [...r.querySelectorAll('td')].slice(1, 9).map(c => parseInt(c.textContent)))")
    check("the lengths of wait of a class add up to its count", [row[0] == sum(row[1:]) for row in counts], [True] * 5)
    check("the work is counted", page.locator("#work .tile strong").evaluate_all("all => all.every(s => /^[0-9]+$/.test(s.textContent))"), True)
    check("a month without an update not confirmed as installed says nothing of them", [page.locator("#unconfirmed").count(), page.locator("#work svg rect.bar.second").count(), "confirmed" in page.locator("#work").text_content()], [0, 0, False])
    check("without them the counts are two rows of two", page.locator("#work .tiles .tile").evaluate_all("all => { const rows = {}; for (const t of all) { const y = Math.round(t.getBoundingClientRect().top); (rows[y] = rows[y] || []).push(t.id); } return Object.keys(rows).map(Number).sort((a, b) => a - b).map(y => rows[y]); }"), [["work-runs", "work-restarts"], ["work-installed", "work-failed"]])
    check("a bar says what it is when pointed at", page.locator("#work svg rect title").first.text_content().endswith(" installed"), True)
    rings = dict(page.locator("#by-tag tbody tr").evaluate_all("all => all.map(r => [r.querySelector('td.name').textContent.trim(), [r.querySelector('td[data-label=Devices]').textContent.trim(), (r.querySelector('td[data-label=\"Up to date now\"]') || {textContent: ''}).textContent.trim()]])"))
    check("the tags of the first group: the two rings the devices are in with their devices and how they stand now, and one no device is in any more",
          rings, {"ring:broad": ["4", "25%"], "ring:canary": ["2", "0%"], "ring:retired": ["0", ""]})
    check("the ring nobody is in comes last", page.locator("#by-tag tbody td.name").all_text_contents()[-1], "ring:retired")
    check("the broad ring got better, and says so", page.locator("#by-tag tr:has-text(\"ring:broad\") td[data-label=Change] .label.ok").count(), 1)
    check("the retired ring has no figure of now, and says when it was last counted", [page.locator("#by-tag tr:has-text(\"ring:retired\") td[data-label=\"Up to date now\"]").count(), "last counted on" in page.locator("#by-tag tr:has-text(\"ring:retired\")").text_content()], [0, True])
    check("each with a small line of its own", page.locator("#by-tag svg.spark polyline").count(), 3)
    check("the page fits its window", overflows(page), False)
    page.screenshot(path=shots + "/dashboard-30.png", full_page=True)

    print("1a. the width of the window is used")
    # How many boxes of a row stand beside each other, and whether every
    # row reaches from one edge of the page's room to the other.
    ACROSS = "sel => { const all = [...document.querySelectorAll(sel)]; return all.filter(e => Math.abs(e.getBoundingClientRect().top - all[0].getBoundingClientRect().top) < 2).length; }"
    FILLED = """() => {
        const page = document.querySelector('main.page'), style = getComputedStyle(page);
        const left = page.getBoundingClientRect().left + parseFloat(style.paddingLeft), right = page.getBoundingClientRect().right - parseFloat(style.paddingRight);
        return [...document.querySelectorAll('.part > .tiles, .part > .dash, .part > .box')].filter(row => {
            const kids = row.matches('.box') ? [row] : [...row.children];
            return Math.abs(Math.min(...kids.map(k => k.getBoundingClientRect().left)) - left) > 1 || Math.abs(Math.max(...kids.map(k => k.getBoundingClientRect().right)) - right) > 1;
        }).map(row => row.parentElement.id + ' ' + row.className);
    }"""
    for width, tiles, charts, tables in ((1920, 8, 2, 3), (1440, 4, 2, 3), (1100, 4, 1, 2)):
        page.set_viewport_size({"width": width, "height": 900})
        check("at %d wide: counts, charts and tables beside each other" % width,
              [page.evaluate(ACROSS, "#now > .tiles .tile"), page.evaluate(ACROSS, ".dash.charts > .box"), page.evaluate(ACROSS, ".dash.three > .box")], [tiles, charts, tables])
        check("at %d wide: every row reaches both edges" % width, page.evaluate(FILLED), [])
        check("at %d wide: no table is wider than its box" % width, page.locator(".box").evaluate_all("all => all.filter(b => [...b.querySelectorAll('table')].some(t => t.getBoundingClientRect().right > b.getBoundingClientRect().right + 1)).map(b => b.id)"), [])
        check("at %d wide: the page fits its window" % width, overflows(page), False)
        check("at %d wide: the scale of a chart can be read" % width, page.locator("#patched text.axis").first.evaluate("t => t.getBoundingClientRect().height >= 9"), True)
        page.screenshot(path="%s/dashboard-%d.png" % (shots, width), full_page=True)
    page.set_viewport_size({"width": 1440, "height": 900})

    print("1c. every count of devices leads to exactly those devices")
    page.goto(url + "/dashboard")
    links = page.locator("#now > .tiles a.tile[href^='/?of=state:'], #now .part-head a[href^='/?of='], #pending-now td[data-label=Devices] a, #by-tag td[data-label=Devices] a, #by-tag td[data-label=\"With a security fix pending\"] a").evaluate_all(
        "all => all.map(a => [a.getAttribute('href'), parseInt(a.matches('.tile') ? a.querySelector('strong').textContent : a.textContent)])")
    check("the counts at the head that count devices, and each kind and system, are links", len(links) >= 8, True)
    wrong = []
    for href, count in links:
        page.goto(url + href)
        listed = page.locator("table.list td.name a[href^='/devices/']").count()
        if listed != count:
            wrong.append("%s counts %d and lists %d" % (href, count, listed))
    check("each lists as many devices as it counted", wrong, [])
    page.goto(url + "/dashboard")
    check("the count of devices up to date says of how many, once", [page.locator("#now meter").count(), page.locator("#now .box header").count()], [1, 0])
    check("few words stand before the first chart", len(page.locator("#over-time .part-head .meta").text_content()) < 60, True)
    check("a month whose days are all counted one way says nothing of how they are counted", page.locator("#over-time > p.hint").count(), 0)
    check("reporting, stopped and waiting are every device", sum(int(n) for n in page.locator("#fleet figcaption .series strong").all_text_contents()[1:]) <= int(page.locator("#fleet figcaption .series strong").first.text_content()), True)

    print("1b. the addresses of the two pages it was")
    for old, now in (("/overview?by=site", "/dashboard?by=site"), ("/dashboards?days=90&by=ring", "/dashboard?days=90&by=ring"), ("/overview", "/dashboard")):
        page.goto(url + old)
        check("%s leads to the page" % old, page.url, url + now)
    with page.expect_download() as old_sheet:
        page.evaluate("location.href = '/dashboards.csv?days=30'")
    check("the spreadsheet's old address still gives the spreadsheet", old_sheet.value.suggested_filename.endswith(".csv"), True)
    page.goto(url + "/dashboard")

    print("2. a longer time, and another group")
    page.click(".ranges .chip:has-text('90 days')")
    page.wait_for_url("**/dashboard?*days=90*")
    check("90 days is chosen", page.locator(".ranges .chip.on").all_text_contents(), ["90 days"])
    unsure = page.locator("#unconfirmed")
    check("a quarter has three updates not confirmed as installed: a count of their own, with what that means and what to do", [unsure.count(), unsure.locator("strong").text_content() if unsure.count() else "", "Look on the machine" in (unsure.text_content() if unsure.count() else "")], [1, "3", True])
    check("the chart draws each on its day, and its key says the same number", [page.locator("#work svg rect.bar.second").count(), page.locator("#work figcaption .series.second strong").text_content()], [3, "3 in all"])
    check("the count has a row of its own, as wide as two of the others, and is not one box left over", unsure.evaluate("u => u.getBoundingClientRect().width > 1.8 * u.parentElement.querySelector('.tile:not(.wide)').getBoundingClientRect().width") if unsure.count() else False, True)
    check("the counts stand two to a row by what they count: the runs and restarts, then installed and failed, with no count beside a hole",
          page.locator("#work .tiles .tile:not(.wide)").evaluate_all("all => { const rows = {}; for (const t of all) { const y = Math.round(t.getBoundingClientRect().top); (rows[y] = rows[y] || []).push(t.id); } return Object.keys(rows).map(Number).sort((a, b) => a - b).map(y => rows[y]); }"),
          [["work-runs", "work-restarts"], ["work-installed", "work-failed"]])
    check("the updates not confirmed as installed are directly under installed and failed, and nothing is under them but the table",
          page.evaluate("() => { const u = document.querySelector('#unconfirmed').getBoundingClientRect(), i = document.querySelector('#work-installed').getBoundingClientRect(), f = document.querySelector('#work-failed').getBoundingClientRect(); const below = [...document.querySelectorAll('#work .tiles .tile')].filter(t => t.getBoundingClientRect().top > u.top + 1).length; const table = document.querySelector('#work table.list'); return [u.top >= Math.max(i.bottom, f.bottom) - 1, u.top - Math.max(i.bottom, f.bottom) < 20, below, !table || table.getBoundingClientRect().top >= u.bottom - 1]; }"), [True, True, 0, True])
    check("the three days nobody counted break each line in two", [stretches(page, "patched", "ok"), stretches(page, "exposure", "second"), stretches(page, "fleet", "plain")], [2, 2, 2])
    check("nothing is drawn outside its chart", page.evaluate(DRAWN), [])
    page.click("#by-tag .chip:has-text('site')")
    page.wait_for_url("**/dashboard?*by=site*")
    check("the length of time is kept", page.locator(".ranges .chip.on").all_text_contents(), ["90 days"])
    check("the tags of the group chosen", sorted(page.locator("#by-tag tbody td.name").all_text_contents()), ["site:austin", "site:berlin", "site:lisbon"])
    check("the page has come back to the group's box", page.evaluate("location.hash"), "#by-tag")
    page.click(".ranges .chip:has-text('365 days')")
    page.wait_for_url("**/dashboard?*days=365*")
    check("the group is kept", page.locator("#by-tag .chip.on").all_text_contents(), ["site"])
    check("a year opens with one sentence, of the day from which only reporting devices are counted", [page.locator("#over-time > p.hint").count(), page.locator("#over-time > p.hint").text_content().count(". ")], [1, 0])
    check("where the numbers begin, and the days nobody counted, are said under the first chart", "The numbers begin on" in page.locator("#patched p.hint").text_content() and "3 days since were not counted" in page.locator("#patched p.hint").text_content(), True)
    check("and from which day only reporting devices are counted, which its oldest days were not", "was still counted by its last report" in page.locator("#over-time > p.hint").text_content(), True)
    check("nothing is drawn outside its chart", page.evaluate(DRAWN), [])
    check("the page fits its window", overflows(page), False)
    page.screenshot(path=shots + "/dashboard-365.png", full_page=True)

    print("3. the spreadsheet")
    with page.expect_download() as got:
        page.click("a.button:has-text('spreadsheet')")
    path = got.value.path()
    with open(path, newline="", encoding="utf-8") as f:
        lines = list(csv.reader(f))
    check("its first line", lines[0], ["day", "of", "number", "value"])
    days = sorted({line[0] for line in lines[1:]})
    check("it has the 117 made-up days that were counted, and today", len(days), 118)
    check("it has the fleet's numbers and the tags'", sorted({line[1].split(" ")[0] for line in lines[1:]}), ["every", "tag"])
    check("every value is a whole number", all(line[3].isdigit() for line in lines[1:]), True)

    print("4. at a phone's width")
    phone = browser.new_context(viewport={"width": 390, "height": 844}, device_scale_factor=2)
    small = watched(sign_in(phone, "sam", "demo-password-123"))
    small.goto(url + "/dashboard?days=90")
    check("the page fits its window", overflows(small), False)
    check("the charts are all there", small.locator(".chart svg").count(), 5)
    check("no table is wider than its box", small.locator(".box").evaluate_all("all => all.filter(b => [...b.querySelectorAll('table')].some(t => t.getBoundingClientRect().right > b.getBoundingClientRect().right + 1)).map(b => b.id)"), [])
    check("a chart is as wide as its box allows", small.locator("#patched svg").evaluate("s => s.getBoundingClientRect().width > 300"), True)
    small.screenshot(path=shots + "/dashboard-phone.png", full_page=True)

    print("5. with scripts turned off")
    plain = browser.new_context(viewport={"width": 1440, "height": 900}, java_script_enabled=False)
    off = sign_in(plain, "sam", "demo-password-123")
    off.click("nav.menu a:has-text('Dashboard')")
    check("the counts are there", off.locator("#now > .tiles .tile").count(), 8)
    check("the charts are drawn", off.locator(".chart svg polyline").count() > 5, True)
    off.click(".ranges .chip:has-text('90 days')")
    check("a length of time is a link", off.locator(".ranges .chip.on").all_text_contents(), ["90 days"])
    off.click("#by-tag .chip:has-text('site')")
    check("so is a group", len(off.locator("#by-tag tbody td.name").all_text_contents()), 3)

    print("6. someone who is not signed in")
    # morgan, an administrator, would have to make a role for this; the
    # program's own tests do. Here it is enough that the page is the
    # area named overview's: whoever is not signed in is sent to sign in.
    nobody = browser.new_context()
    stranger = nobody.new_page()
    stranger.goto(url + "/dashboard")
    check("the page asks who is there", stranger.url.endswith("/login"), True)

    print("7. the words and the lines of the page in every palette, dark and light")
    still = browser.new_context(viewport={"width": 1440, "height": 900}, reduced_motion="reduce")
    seen = watched(sign_in(still, "sam", "demo-password-123"))
    seen.goto(url + "/account")
    palettes = seen.eval_on_selector_all("input[name=palette]", "all => all.map(e => e.value)")
    check("there are ten palettes", len(palettes), 10)
    # By ring, the group the demo's devices carry tags of: the table then
    # has every kind of line it can have, a change for the better among them.
    seen.goto(url + "/dashboard?days=90&by=ring")
    for palette in palettes:
        for version in ("dark", "light"):
            # Drawn as the account page would have it drawn, without changing the account.
            seen.evaluate("([palette, version]) => { const h = document.documentElement; h.dataset.palette = palette; if (version == 'light') h.dataset.theme = 'light'; else delete h.dataset.theme; }", [palette, version])
            found = seen.evaluate(CONTRAST, WORDS + DRAWINGS)
            weak = sorted("%s at %s" % (kind, "nothing to measure" if found[kind] is None else "%.2f" % found[kind]) for kind, _ in WORDS if found[kind] is None or found[kind] < 4.5)
            weak += sorted("%s at %s" % (kind, "nothing to measure" if found[kind] is None else "%.2f" % found[kind]) for kind, _ in DRAWINGS if found[kind] is None or found[kind] < 3)
            check("%s %s: the words stand out at 4.5 to 1 or better and what is drawn at 3 to 1" % (palette, version), weak, [])
            if palette in (palettes[0], palettes[-1]):
                seen.screenshot(path="%s/dashboard-%s-%s.png" % (shots, palette, version), full_page=True)

    check("no page reported a fault of its own", faults, [])
    browser.close()

print()
print("all passed" if fails == 0 else "%d failed" % fails)
sys.exit(1 if fails else 0)
