"""Photograph the home version's page, without a computer to install it on.

    home-shots.py                 the README's two pictures, into assets/screens
    home-shots.py <directory>     every tab at five window sizes, into that
                                  directory, with a line for each that says how
                                  many rows are seen and whether the page fits

A test serves the page of a made-up computer (tools/home-example.json, or the
scan PB_HOME_SCAN names, as "patchbreech scan --json" writes it) on this
machine's own address, port 8495, and a browser looks at it. PB_HOME_FIRST=1
serves a computer nobody has set up, and photographs the first run alone.
Needs Go and Playwright.
"""
import json
import os
import pathlib
import subprocess
import sys
import tempfile
import time
import urllib.request

from playwright.sync_api import sync_playwright

HERE = pathlib.Path(__file__).resolve().parent.parent
PORT = 8495
FIRST = bool(os.environ.get("PB_HOME_FIRST"))
SIZES = [(1008, 708), (1280, 816), (1536, 800), (1920, 1040), (400, 760)]
# Each tab, with the box that scrolls and what is a row in it.
TABS = {
    "updates": (".list", ".row"),
    "software": (".view .scroll", ".prog"),
    "security": (".view .scroll", ".item"),
    "history": (".view .scroll", ".entry"),
    "settings": (".view", ".set"),
}
SEEN = """([box, row]) => {
  const b = document.querySelector(box), rows = b ? [...b.querySelectorAll(row)] : [];
  const at = b ? b.getBoundingClientRect() : { top: 0, bottom: 0 };
  const seen = rows.filter((x) => { const q = x.getBoundingClientRect(); return q.top >= at.top - 1 && q.bottom <= at.bottom + 1; }).length;
  const app = document.querySelector('.app').getBoundingClientRect();
  const fits = Math.abs(app.width - innerWidth) <= 1 && Math.abs(app.height - innerHeight) <= 1;
  return seen + ' of ' + rows.length + ' rows seen, ' + (fits ? 'fits' : 'DOES NOT FIT');
}"""


def way_in(key):
    """An address that lets one browser in, as the program itself asks for it."""
    r = urllib.request.Request(f"http://127.0.0.1:{PORT}/api/code", data=b"", headers={"Authorization": "Bearer " + key})
    with urllib.request.urlopen(r, timeout=10) as a:
        return f"http://patchbreech.localhost:{PORT}/in?code=" + json.load(a)["code"]


def look(pw, key, folder):
    browser = pw.chromium.launch()
    wrong = 0

    def page_at(width, height, scale):
        page = browser.new_page(viewport={"width": width, "height": height}, device_scale_factor=scale)
        page.set_default_timeout(20000)
        page.on("pageerror", lambda e: print("ERROR on the page:", e))
        page.goto(way_in(key))
        page.wait_for_selector('.first' if FIRST else '[data-k="go"]')
        # The fox and the quilt come to rest.
        page.wait_for_timeout(2500)
        return page

    if folder is None:
        for name, width, height in [("home", 1440, 900), ("home-small", 400, 760)]:
            page = page_at(width, height, 2)
            page.screenshot(path=str(HERE / "assets" / "screens" / f"{name}.png"))
            print(name + ".png")
            page.close()
        return 0
    for width, height in SIZES:
        page = page_at(width, height, 1)
        for tab, what in TABS.items():
            if FIRST or width <= 760:
                if tab != "updates":
                    continue
            else:
                page.click(f'[data-k="{tab}"]')
                page.wait_for_timeout(350)
            said = "" if FIRST else page.evaluate(SEEN, list(what))
            wrong += "DOES NOT" in said
            print(f"{width}x{height} {'first run' if FIRST else tab}: {said}")
            page.screenshot(path=f"{folder}/{width}x{height}-{'first-run' if FIRST else tab}.png")
        page.close()
    return 1 if wrong else 0


def main():
    folder = sys.argv[1] if len(sys.argv) > 1 else None
    if folder:
        os.makedirs(folder, exist_ok=True)
    scan = os.environ.get("PB_HOME_SCAN") or str(HERE / "tools" / "home-example.json")
    with tempfile.TemporaryDirectory() as tmp:
        program = f"{tmp}/home.test"
        subprocess.run(["go", "-C", str(HERE), "test", "-c", "-o", program, "./internal/home"], check=True, env={**os.environ, "CGO_ENABLED": "0"})
        env = {**os.environ, "PATCHBREECH_SHOW": os.path.abspath(scan), "PATCHBREECH_SHOW_FIRST": "1" if FIRST else ""}
        server = subprocess.Popen([program, "-test.run", "^TestShowThePage$", "-test.timeout", "30m"], env=env, stdout=subprocess.PIPE, text=True, cwd=tmp)
        try:
            key = ""
            for line in server.stdout:
                if line.startswith("KEY "):
                    key = line.split()[1]
                    break
            if not key:
                sys.exit("the page was not served; is something else on port 8495?")
            for _ in range(50):
                try:
                    way_in(key)
                    break
                except OSError:
                    time.sleep(0.2)
            with sync_playwright() as pw:
                return look(pw, key, folder)
        finally:
            server.terminate()
            server.wait()


sys.exit(main())
