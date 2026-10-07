"""Photograph the pages the README shows, from a portal started by tools/demo.sh.

    readme-shots.py <portal url> <administrator token file> <output directory> <finished job path> <roll-out job path>

Needs Playwright. The pictures are dark theme, 1280 pixels wide, and as tall
as the page.
"""
import sys
from playwright.sync_api import sync_playwright

url, token_file, out, done_job, rollout_job = sys.argv[1:6]
token = open(token_file).read().strip()

with sync_playwright() as p:
    browser = p.chromium.launch()
    page = browser.new_context(viewport={"width": 1280, "height": 720}, device_scale_factor=1).new_page()
    page.goto(url + "/login")
    page.screenshot(path=f"{out}/login.png", full_page=True)
    page.fill("#token", token)
    page.click("button.primary")
    page.wait_for_url(url + "/")
    device = page.get_attribute("a[href^='/devices/']:has-text('web-01')", "href")
    for name, path in (("overview", "/overview"), ("devices", "/"), ("device", device), ("patches", "/patches?tick=security"),
                       ("job", done_job), ("rollout", rollout_job), ("jobform", "/jobs/new"), ("accounts", "/accounts")):
        page.goto(url + path)
        page.screenshot(path=f"{out}/{name}.png", full_page=True)
        wide = page.evaluate("document.documentElement.scrollWidth > window.innerWidth")
        print(f"{name}: {'OVERFLOWS' if wide else 'fits'}")
    browser.close()
