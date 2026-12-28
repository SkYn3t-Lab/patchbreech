#!/usr/bin/env python3
"""Check roles in a real browser.

  roles.py <portal address> <folder for pictures of the pages>

Against a portal started by tools/demo.sh: morgan, an admin, makes a role on
the Roles page and an account with it, the way a person would. The new
account signs in, in a browser of its own, and the test checks that it sees
only what the role has, in the menu and on a device's page, and that what it
may not do is refused when it is asked for anyway. Morgan then gives the
role more, and the account has it at its next page, with the session it
had. The Roles page is also opened at a phone's width. At the end the role
is deleted, its account is given another in the same form, and the account
is deleted too.

The pictures go into <folder>/roles. Needs Playwright.
tests/browser/run.sh runs it.
"""
import os
import sys

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
shots = os.path.join(out, "roles")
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
    return page


def menu(page):
    return page.eval_on_selector_all("nav.menu a", "all => all.map(a => a.textContent.trim())")


def buttons(page):
    """Every button a person could press on the page, but signing out and
    searching."""
    return page.eval_on_selector_all(
        "button", "all => all.filter(b => b.offsetParent !== null && !b.closest('form[action=\"/logout\"]') && !b.closest('form.search')).map(b => b.textContent.trim())")


def asked_anyway(page, path, body):
    """The status of a form sent from the page itself, with its own token,
    for something the page does not offer."""
    return page.evaluate("""async ([path, body]) => {
        const csrf = document.querySelector('input[name=csrf]').value;
        const r = await fetch(path, {method: 'POST', redirect: 'manual', headers: {'Content-Type': 'application/x-www-form-urlencoded'}, body: 'csrf=' + csrf + '&' + body});
        return [r.status, (await r.text()).slice(0, 60)];
    }""", [path, body])


def overflows(page):
    return page.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth")


with sync_playwright() as p:
    browser = p.chromium.launch()
    faults = []
    admin_context = browser.new_context(viewport={"width": 1440, "height": 900})
    admin = sign_in(admin_context, "morgan", "demo-password-123")
    admin.on("pageerror", lambda e: faults.append(str(e)))

    print("1. an admin makes a role")
    check("the menu of an admin is eight entries, Admin the last", menu(admin),
          ["Dashboard", "Devices", "Patches", "Inventory", "Jobs", "Tags", "Reports", "Admin"])
    check("and it fits: neither the menu nor the side it is in has to be scrolled",
          admin.evaluate("(() => { const m = document.querySelector('nav.menu'), s = document.querySelector('aside.side');"
                         " return [m.scrollHeight <= m.clientHeight + 1, s.scrollHeight <= window.innerHeight + 1, window.innerHeight]; })()")[:2], [True, True])
    admin.set_viewport_size({"width": 1366, "height": 640})
    check("on a short screen too",
          admin.evaluate("(() => { const s = document.querySelector('aside.side'); return s.scrollHeight <= window.innerHeight + 1; })()"), True)
    admin.set_viewport_size({"width": 1440, "height": 900})
    admin.click("nav.menu a:has-text('Admin')")
    check("Admin opens on the settings, with its pages as tabs",
          [admin.locator("h1").inner_text(), admin.eval_on_selector_all("nav.tabs a", "all => all.map(a => a.textContent.trim())")],
          ["Settings", ["Settings", "Sign-in providers", "Webhooks", "Accounts", "Roles", "Activity", "Logs"]])
    admin.click("nav.tabs a[href='/roles']")
    check("the page lists the three built-in roles", admin.eval_on_selector_all("td.name", "all => all.map(td => td.firstChild.textContent.trim())"), ["viewer", "operator", "admin"])
    check("and offers no change to them", admin.locator("a[href^='/roles?edit=']").count() + admin.locator("form[action$='/delete']").count(), 0)
    offered = admin.eval_on_selector_all("select[id^=p_]", "all => all.map(s => [s.id.slice(2), s.value, Array.from(s.options).map(o => o.value).join(',')])")
    check("the form offers every permission, each at no access", [o[1] for o in offered], ["none"] * 17)
    check("with read where there is something to read and write where there is something to do",
          {o[0]: o[2] for o in offered if o[0] in ("devices", "install", "logs", "tags", "keys")},
          {"devices": "none,read,write", "install": "none,write", "logs": "none,read", "tags": "none,read,write", "keys": "none,write"})
    check("each permission's list and its meaning lie inside the form's box, whole", admin.eval_on_selector_all("select[id^=p_]", """all => all.filter(s => { const b = s.closest('.box').getBoundingClientRect(), r = s.getBoundingClientRect(), h = s.closest('.setting').querySelector('.hint').getBoundingClientRect(); return r.right > b.right + 1 || h.right > b.right + 1 || r.width < 80; }).length"""), 0)
    admin.fill("#name", "auditor")
    admin.fill("#about", "Looks, and touches nothing")
    admin.select_option("#p_devices", "read")
    admin.select_option("#p_jobs", "read")
    admin.screenshot(path=shots + "/roles-form.png", full_page=True)
    admin.click("button:has-text('Make the role')")
    check("the role is listed with what it has", admin.locator("tr:has(td.name:has-text('auditor')) summary").inner_text(), "devices: read; jobs: read")
    admin.click("tr:has(td.name:has-text('auditor')) summary")
    check("and every permission with its level", admin.locator("tr:has(td.name:has-text('auditor')) li[data-permission]").count(), 17)
    admin.screenshot(path=shots + "/roles.png", full_page=True)

    print("2. an account with the role")
    admin.goto(url + "/accounts")
    admin.fill("#name", "robin")
    admin.select_option("#role", "auditor")
    admin.fill("#password", "auditor-password-123")
    admin.click("button:has-text('Make account')")
    check("the account is made with it", admin.locator("tr:has(td.name:has-text('robin')) select[name=role]").input_value(), "auditor")

    print("3. what the account sees")
    robin_context = browser.new_context(viewport={"width": 1440, "height": 900})
    robin = sign_in(robin_context, "robin", "auditor-password-123")
    robin.on("pageerror", lambda e: faults.append(str(e)))
    check("it is signed in, and on the devices", robin.url.rstrip("/"), url)
    check("its menu has what the role reads, and nothing else", menu(robin), ["Devices", "Patches", "Jobs"])
    check("the devices page offers it nothing to press", buttons(robin), [])
    check("nor a link to add a device or make a job", robin.locator("a[href='/add'], a[href^='/jobs/new']").count(), 0)
    robin.click("table.list td.name a >> nth=0")
    device = robin.url
    check("a device's page offers it nothing to press", buttons(robin), [])
    check("nor a box to tick, nor the hardware, which is inventory", robin.locator("input[type=checkbox]").count() + robin.locator("text=Hardware and system").count(), 0)
    robin.screenshot(path=shots + "/device-as-auditor.png", full_page=True)
    robin.goto(url + "/patches")
    check("the patches page offers it nothing to press", buttons(robin), [])
    robin.goto(url + "/jobs")
    check("the jobs page offers it no new job", buttons(robin) + robin.eval_on_selector_all("a.button", "all => all.map(a => a.textContent.trim())"), [])

    print("4. what it may not do, asked for anyway")
    for path in ("/settings", "/accounts", "/roles", "/scripts", "/tags", "/activity", "/overview", "/inventory", "/add", "/jobs/new"):
        response = robin.goto(url + path)
        check("%s is refused" % path, [response.status, robin.inner_text("body")[:21]], [403, "Your role is auditor,"])
    robin.goto(device)
    act = device.replace(url, "") + "/act"
    check("a check sent without the button is refused", asked_anyway(robin, act, "do=check"),
          [403, 'Your role is auditor, which does not have the permission "De'])
    check("so is an install", asked_anyway(robin, act, "do=all")[0], 403)
    check("and a restart", asked_anyway(robin, act, "do=reboot")[0], 403)
    check("and a tag", asked_anyway(robin, device.replace(url, "") + "/tags", "tag=linux")[0], 403)
    check("and a role for itself", asked_anyway(robin, "/accounts/robin/role", "role=admin")[0], 403)

    print("5. the role is given more, and the account has it at its next page")
    admin.goto(url + "/roles?edit=auditor")
    check("the form to change it shows what it has", [admin.input_value("#p_devices"), admin.input_value("#p_jobs"), admin.input_value("#p_install")], ["read", "read", "none"])
    admin.select_option("#p_devices", "write")
    admin.select_option("#p_install", "write")
    admin.click("button:has-text('Save the role')")
    robin.reload()
    check("the buttons it may now press are on the page", buttons(robin), ["Install ticked", "Install security fixes", "Install everything", "Check for updates"])
    robin.click("button:has-text('Check for updates')")
    check("pressing one makes the job, which it may read", [robin.url.startswith(url + "/jobs/"), robin.locator("h1").inner_text()[:5]], [True, "Check"])
    check("and offers it nothing to press there: jobs it only reads", buttons(robin), [])
    check("a restart is still refused", asked_anyway(robin, act, "do=reboot")[0], 403)

    print("5a. the job form offers what a role holds, and says what it leaves out")
    admin.goto(url + "/roles")
    admin.fill("#name", "planner")
    admin.select_option("#p_jobs", "write")
    admin.click("button:has-text('Make the role')")
    admin.goto(url + "/accounts")
    admin.fill("#name", "pia")
    admin.select_option("#role", "planner")
    admin.fill("#password", "planner-password-123")
    admin.click("button:has-text('Make account')")
    pia_context = browser.new_context(viewport={"width": 1440, "height": 900})
    pia = sign_in(pia_context, "pia", "planner-password-123")
    check("with jobs alone, a person lands on the jobs", pia.url, url + "/jobs")
    pia.click("a.button:has-text('New job') >> nth=0")
    check("the form offers no installing, no refresh, no scripts and no restart",
          pia.locator("input[name=mode][type=radio], input[name=pre_refresh], input[name=pre_script], input[name=post_script], select[name=reboot]").count(), 0)
    check("and says each in a line", pia.eval_on_selector_all("[data-left-out]", "all => all.map(e => e.dataset.leftOut)"), ["devices", "scripts", "software", "install", "restart"])
    check("in words", pia.locator("[data-left-out=install]").inner_text(),
          'Left out: installing updates, so this job installs none. Your role, planner, does not have the permission "Installing updates".')
    check("and of software by name", pia.locator("[data-left-out=software]").inner_text(),
          'Left out: installing, uninstalling and rolling back software by name. Your role, planner, does not have the permission "Installing updates".')
    pia.fill("#title", "Nothing much")
    pia.check("input[name=device] >> nth=0")
    pia.click("button:has-text('Save and enable the job')")
    check("what it offers is taken: the job is made", [pia.url.startswith(url + "/jobs/"), pia.locator("h1").inner_text()], [True, "Nothing much"])
    pia.click("button:has-text('Delete')")
    admin.goto(url + "/accounts")
    admin.locator("tr:has(td.name:has-text('pia')) button:has-text('Delete')").click()
    admin.goto(url + "/roles")
    admin.locator("tr:has(td.name:has-text('planner')) button:has-text('Delete')").click()
    check("the job, the account and the role are removed again", admin.locator("td.name:has-text('planner')").count(), 0)

    print("6. at a phone's width")
    phone_context = browser.new_context(viewport={"width": 390, "height": 844}, device_scale_factor=2, is_mobile=True, has_touch=True)
    phone = sign_in(phone_context, "morgan", "demo-password-123")
    phone.goto(url + "/roles?edit=auditor")
    check("the Roles page fits", overflows(phone), False)
    check("every permission's list and its meaning lie inside the form's box, whole", phone.eval_on_selector_all("select[id^=p_]", """all => all.filter(s => { const b = s.closest('.box').getBoundingClientRect(), r = s.getBoundingClientRect(), h = s.closest('.setting').querySelector('.hint').getBoundingClientRect(); return r.right > b.right + 1 || h.right > b.right + 1 || r.width < 80; }).length"""), 0)
    phone.screenshot(path=shots + "/roles-phone.png", full_page=True)
    phone.goto(url + "/accounts")
    check("the Accounts page fits", overflows(phone), False)

    print("7. deleting the role says where its account goes")
    admin.goto(url + "/roles")
    row = admin.locator("tr:has(td.name:has-text('auditor'))")
    check("the form asks which role its account is given", row.locator("select[name=move_to]").count(), 1)
    row.locator("select[name=move_to]").select_option("viewer")
    row.locator("button:has-text('Delete')").click()
    check("the role is gone", admin.locator("td.name:has-text('auditor')").count(), 0)
    robin.goto(url + "/")
    check("its account is a viewer at its next page", menu(robin), ["Dashboard", "Devices", "Patches", "Inventory", "Jobs", "Tags", "Reports", "Admin"])
    robin.click("a.brand")
    check("the logo leads to the dashboard", robin.url, url + "/dashboard")
    admin.goto(url + "/accounts")
    admin.locator("tr:has(td.name:has-text('robin')) button:has-text('Delete')").click()
    check("and is deleted, which leaves the portal as it was", admin.locator("td.name:has-text('robin')").count(), 0)
    check("no page reported a fault of its own", faults, [])
    browser.close()

print()
print("all passed" if fails == 0 else "%d failed" % fails)
sys.exit(1 if fails else 0)
