#!/usr/bin/env python3
"""Check the forms for who is told of a job, goals and device lists in a real
browser.

  tells.py <portal address> <folder for pictures of the pages>

Against a portal started by tools/demo.sh: morgan, an administrator, makes a
job for later that names sam as co-owner, takes sam off again on the page of
who is told, sets a goal and removes it, and reads a device list to see what
it would change, without applying it. The pages are also read at a phone's
width. The job is deleted at the end.

The pictures go into <folder>/tells. Needs Playwright.
tests/browser/run.sh runs it.
"""
import os
import sys

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
shots = os.path.join(out, "tells")
os.makedirs(shots, exist_ok=True)
fails = 0


def check(what, got, want):
    global fails
    if got == want:
        print("  ok    " + what)
    else:
        fails += 1
        print("  FAIL  %s: got %r, want %r" % (what, got, want))


def fits_a_phone(page):
    page.set_viewport_size({"width": 390, "height": 844})
    check("the page fits a phone", page.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth"), False)
    page.set_viewport_size({"width": 1440, "height": 900})


def owners(page):
    return page.locator("dt:text-is('Co-owners') + dd").inner_text().strip()


with sync_playwright() as p:
    browser = p.chromium.launch()
    page = browser.new_context(viewport={"width": 1440, "height": 900}).new_page()
    faults = []
    page.on("pageerror", lambda e: faults.append(str(e)))
    page.on("console", lambda m: faults.append(m.text) if m.type == "error" else None)
    page.goto(url + "/login")
    page.fill("#name", "morgan")
    page.fill("#token", "demo-password-123")
    page.click("button.primary")
    page.wait_for_url(url + "/")

    print("1. a job with a co-owner")
    page.goto(url + "/jobs/new")
    page.fill("#title", "tells check")
    page.locator(".picker[data-name=device] .picker-found label", has_text="web-01").click()
    page.check("input[name=when][value=recurring]")
    page.fill("input[name=cron]", "0 3 1 1 *")
    page.click("summary:has-text('Tell people when a run starts')")
    page.locator(".picker[data-name=co_owner] .picker-found label", has_text="sam").click()
    page.screenshot(path=os.path.join(shots, "new-job.png"), full_page=True)
    page.click("button.primary:has-text('Save and enable')")
    check("the job's page names the co-owner", owners(page), "sam")
    job = page.url

    print("2. who is told, changed")
    page.click("a:text-is('Change')")
    fits_a_phone(page)
    page.locator(".picker[data-name=co_owner] .picker-chosen label", has_text="sam").click()
    page.click("button.primary")
    check("nobody co-owns it now", owners(page), "none")

    print("3. a goal")
    page.goto(url + "/reports")
    page.fill("#goal_name", "tells check")
    page.fill("#due", "2099-03-01")
    page.click("button.primary:text-is('Set the goal')")
    row = page.locator("tr[data-goal]", has_text="tells check")
    check("it says how far along", "devices are clear" in row.inner_text(), True)
    page.screenshot(path=os.path.join(shots, "goals.png"), full_page=True)
    fits_a_phone(page)
    row.locator("button.danger").click()
    check("removed", page.locator("tr[data-goal]", has_text="tells check").count(), 0)

    print("4. a device list, looked at")
    page.goto(url + "/tags")
    page.click("a:text-is('Set tags from a file')")
    page.set_input_files("#file", files=[{"name": "list.csv", "mimeType": "text/csv", "buffer": b"web-01,listed\nnot-yet,listed\noops\n"}])
    page.click("button.primary:text-is('Show what would change')")
    check("the line that cannot be read is named", page.locator("#problems li").all_inner_texts(), ["line 3: it names no tag for oops"])
    check("and there is a button that applies the rest", page.locator("button[name=apply]").count(), 1)
    page.screenshot(path=os.path.join(shots, "list.png"), full_page=True)
    fits_a_phone(page)

    page.goto(job)
    page.click("button.danger:text-is('Delete')")
    check("the browser reported no fault", faults, [])
    browser.close()

print("\nall passed" if not fails else "\n%d failed" % fails)
sys.exit(1 if fails else 0)
