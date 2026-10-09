"""Photograph every page of a portal started by tools/demo.sh, for the README's tour.

    readme-shots.py <portal url> <administrator token file> <output directory> <finished job path> <roll-out job path> <policy path>

Needs Playwright. The pictures are dark theme and all the same size, 1440 by
900, so that tools/make-tour.py can join them into one moving picture.

The Logs page shows the address each request came from, so reach the portal
on its own machine's loopback address (through an SSH tunnel if the browser
is elsewhere) and no address of yours ends up in a picture.
"""
import os
import sys
from playwright.sync_api import sync_playwright

url, token_file, out, done_job, rollout_job, policy = sys.argv[1:7]
token = open(token_file).read().strip()

with sync_playwright() as p:
    browser = p.chromium.launch()
    # PB_SHOT_SIZE=390x844 photographs at another size, to check a narrow screen.
    width, height = (int(n) for n in os.environ.get("PB_SHOT_SIZE", "1440x900").split("x"))
    page = browser.new_context(viewport={"width": width, "height": height}, device_scale_factor=1).new_page()
    page.goto(url + "/login")
    page.screenshot(path=f"{out}/login.png")
    print("login: fits")
    # As the demo's admin, so that the sidebar and the account page show a person.
    page.fill("#name", "morgan")
    page.fill("#token", "demo-password-123")
    page.click("button.primary")
    page.wait_for_url(url + "/")
    device = page.get_attribute("a[href^='/devices/']:has-text('web-01')", "href")
    for name, path in (("overview", "/overview?by=site"), ("dashboards", "/dashboards?days=90&by=site"), ("devices", "/"), ("device", device), ("patches", "/patches?tick=routine"), ("vulnerabilities", "/vulnerabilities"), ("security-settings", "/security-settings"), ("inventory", "/inventory"), ("software", "/inventory/software?q=openssl"), ("containers", "/containers"), ("support", "/support"), ("rules", "/rules"), ("reports", "/reports"),
                       ("jobs", "/jobs"), ("rollout", rollout_job), ("job", done_job), ("jobform", "/jobs/new"),
                       ("policies", "/policies"), ("policy", policy),
                       ("scripts", "/scripts"), ("tags", "/tags"), ("activity", "/activity"), ("logs", "/logs"), ("settings", "/settings"), ("accounts", "/accounts"), ("roles", "/roles"), ("account", "/account")):
        page.goto(url + path)
        if name == "job":
            page.locator("details.run").first.evaluate("e => e.open = true")
        page.screenshot(path=f"{out}/{name}.png")
        wide = page.evaluate("document.documentElement.scrollWidth > window.innerWidth")
        print(f"{name}: {'OVERFLOWS' if wide else 'fits'}")
    browser.close()
