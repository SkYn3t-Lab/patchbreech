#!/usr/bin/env python3
"""Check single sign-on in a real browser.

  browser-sso.py <portal address> <folder for pictures of the pages>

Against a portal started by tools/demo.sh with a client secret, and the
stand-in identity provider tools/browser-test.sh starts beside it, whose
address is in PB_SSO_PROVIDER. The portal is reached by the name localhost
and the provider by its number, so that to the browser they are two sites,
as a portal and a real provider are, and the provider shows a page whose
link sends the browser back, as one does where a person signs in: a cookie
kept to one site, or a form answered with a redirect to another, behaves
here as it will there.

morgan, an admin, sets single sign-on up on the Settings page. A person no
account is connected to is turned away. sam connects his account from his
account page, signs out, and signs in with the one button in a browser
that has never been here. He disconnects, and is turned away again. The
settings are left as they were found.

The pictures go into <folder>/sso. Needs Playwright.
tools/browser-test.sh runs it.
"""
import os
import sys

from playwright.sync_api import sync_playwright

url, out = sys.argv[1:3]
# The same portal by a name, which makes the provider another site.
url = url.replace("127.0.0.1", "localhost")
provider = os.environ.get("PB_SSO_PROVIDER", "")
shots = os.path.join(out, "sso")
os.makedirs(shots, exist_ok=True)
fails = 0
faults = []

if not provider:
    print("  CANNOT RUN: PB_SSO_PROVIDER does not name the stand-in provider; tools/browser-test.sh sets it")
    sys.exit(3)


def check(what, got, want):
    global fails
    if got == want:
        print("  ok    " + what)
    else:
        fails += 1
        print("  FAIL  %s: got %r, want %r" % (what, got, want))


def fresh(browser):
    """A browser that has never been to the portal or the provider."""
    context = browser.new_context()
    page = context.new_page()
    # What the browser itself objects to: a blocked form, a refused script.
    # A page that turns a person away answers 401, which the browser notes.
    page.on("console", lambda m: faults.append(m.text) if m.type == "error" and "status of 401" not in m.text else None)
    page.on("pageerror", lambda e: faults.append(str(e)))
    return context, page


def sign_in(page, name):
    page.goto(url + "/login")
    page.fill("#name", name)
    page.fill("#token", "demo-password-123")
    page.click("button.primary")
    page.wait_for_url(url + "/")


def at_provider(page):
    """Sign in at the provider, whose page it is that sends the browser back."""
    page.wait_for_url(provider + "/authorize?*")
    page.click("#go")


def settings(page, issuer, client, name):
    page.goto(url + "/settings")
    page.fill("#sso_issuer", issuer)
    page.fill("#sso_client", client)
    page.fill("#sso_name", name)
    page.click("form.settings button.primary")
    page.wait_for_url(url + "/settings?saved=1")


with sync_playwright() as pw:
    browser = pw.chromium.launch()

    admin, page = fresh(browser)
    sign_in(page, "morgan")
    page.goto(url + "/login")
    check("with nothing set up, the sign-in page offers a password alone", page.locator("a[href='/login/sso']").count(), 0)
    settings(page, provider, "portal-client", "Acme")
    check("the Settings page says single sign-on is on", page.get_by_text("Single sign-on is on").count(), 1)
    page.screenshot(path=os.path.join(shots, "settings.png"), full_page=True)

    # Somebody the provider knows and no account is connected to.
    context, page = fresh(browser)
    page.goto(url + "/login")
    check("the sign-in page offers it by its name", page.locator("a[href='/login/sso']").inner_text(), "Sign in with Acme")
    page.screenshot(path=os.path.join(shots, "login.png"), full_page=True)
    page.click("a[href='/login/sso']")
    at_provider(page)
    page.wait_for_url(url + "/login/sso/back?*")
    check("a person no account is connected to is turned away", page.get_by_text("no account here that may sign in is connected").count(), 1)
    page.screenshot(path=os.path.join(shots, "turned-away.png"), full_page=True)
    page.goto(url + "/")
    check("and is not signed in", page.url, url + "/login")
    context.close()

    # sam connects his account.
    context, page = fresh(browser)
    sign_in(page, "sam")
    page.goto(url + "/account")
    check("the account page offers to connect", page.locator("form.sso button").inner_text(), "Connect to Acme")
    page.click("form.sso button")
    at_provider(page)
    page.wait_for_url(url + "/account?saved=sso")
    check("after going to the provider and back, the account is connected", page.locator("form.sso button").inner_text(), "Disconnect from Acme")
    check("and the page says so", page.get_by_text("Your account is connected.").count(), 1)
    page.screenshot(path=os.path.join(shots, "connected.png"), full_page=True)
    page.click("form[action='/logout'] button")
    page.wait_for_url(url + "/login")
    context.close()

    # A browser that has never been here signs in with the one button.
    context, page = fresh(browser)
    page.goto(url + "/login")
    page.click("a[href='/login/sso']")
    at_provider(page)
    page.wait_for_url(url + "/")
    check("the button signs sam in and lands on the Dashboard", page.url, url + "/")
    page.goto(url + "/account")
    check("as sam", page.locator("a.who span").last.inner_text(), "sam")
    check("whose account page is shown, not the sign-in page", page.url, url + "/account")
    page.click("form.sso button")
    page.wait_for_url(url + "/account?saved=sso-off")
    check("he disconnects", page.locator("form.sso button").inner_text(), "Connect to Acme")
    context.close()

    context, page = fresh(browser)
    page.goto(url + "/login/sso")
    at_provider(page)
    page.wait_for_url(url + "/login/sso/back?*")
    check("and is turned away again", page.get_by_text("no account here that may sign in is connected").count(), 1)
    context.close()

    # As it was found.
    page = admin.pages[0]
    settings(page, "", "", "")
    page.goto(url + "/login")
    check("with the settings emptied, the button is gone", page.locator("a[href='/login/sso']").count(), 0)
    check("the browser objected to nothing", faults, [])
    browser.close()

if fails:
    print("  %d FAILED" % fails)
    sys.exit(1)
print("  all passed")
