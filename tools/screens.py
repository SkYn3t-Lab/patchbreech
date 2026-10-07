"""Photograph the portal's pages in both themes, at desktop and phone width.

    screens.py <portal url> <administrator token file> <output directory>

Needs Playwright. Run it against the portal that "tests/portal.sh ... keep"
leaves running.
"""
import sys
from playwright.sync_api import sync_playwright

url, token_file, out = sys.argv[1], sys.argv[2], sys.argv[3]
token = open(token_file).read().strip()

with sync_playwright() as p:
    browser = p.chromium.launch()
    for width, height, tag in ((1280, 900, "desktop"), (390, 844, "phone")):
        page = browser.new_context(viewport={"width": width, "height": height}, device_scale_factor=1).new_page()
        page.goto(url + "/login")
        page.screenshot(path=f"{out}/login-dark-{tag}.png", full_page=True)
        page.fill("#token", token)
        page.click("button")
        page.wait_for_url(url + "/")
        device = page.get_attribute("a[href^='/devices/']:has-text('web-01')", "href")
        for theme in ("dark", "light"):
            for name, path in (("devices", "/"), ("device", device), ("add", "/add"), ("jobs", "/jobs"), ("jobform", "/jobs/new"), ("scripts", "/scripts"), ("tags", "/tags"), ("patches", "/patches"), ("activity", "/activity"), ("accounts", "/accounts"), ("account", "/account")):
                page.goto(url + path)
                page.screenshot(path=f"{out}/{name}-{theme}-{tag}.png", full_page=True)
                wide = page.evaluate("document.documentElement.scrollWidth > window.innerWidth")
                print(f"{name}-{theme}-{tag}: {'OVERFLOWS' if wide else 'fits'}")
            page.goto(url + "/")
            page.click("form[action=\"/theme\"] button")
        page.context.close()
    browser.close()
