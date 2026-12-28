#!/usr/bin/env python3
"""Check single sign-on in a real browser, by OpenID Connect and by SAML.

  sso.py <portal address> <folder for pictures of the pages>

Against a portal started by tools/demo.sh with a folder of secrets, and
the stand-in identity provider tests/browser/run.sh starts beside it,
whose address is in PB_SSO_PROVIDER. The portal is reached by the name
localhost and the provider by its number, so that to the browser they are
two sites, as a portal and a real provider are, and the provider shows a
page of its own that sends the browser back, as one does where a person
signs in: by a link for OpenID Connect and by a form that posts for SAML.
A cookie kept to one site, a form answered with a redirect to another, and
a form posted from another site behave here as they will there.

morgan, an admin, adds the stand-in twice on the Sign-in providers page,
once of each kind. For each kind: a person no account is connected to is
turned away; sam connects his account from his account page, signs out,
and signs in with that provider's button in a browser that has never been
here; he disconnects, and is turned away again. Then morgan lets the
provider that speaks SAML make accounts; it makes one, by SCIM, for the
person it signs in, whose first sign-in with the button lands on the
Dashboard; turned off by the provider, that browser is signed out. Both
providers are removed at the end.

The pictures go into <folder>/sso. Needs Playwright.
tests/browser/run.sh runs it.
"""
import json
import os
import sys
import urllib.request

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
    print("  CANNOT RUN: PB_SSO_PROVIDER does not name the stand-in provider; tests/browser/run.sh sets it")
    sys.exit(3)

# The ID, the name on the button, and where the provider's own page is.
KINDS = [("acme", "Acme", provider + "/authorize?*"), ("corp", "Corp", provider + "/saml/sso?*")]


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


def at_provider(page, where):
    """Sign in at the provider, whose page it is that sends the browser back."""
    page.wait_for_url(where)
    page.click("#go")


def scim(method, address, token, body):
    """One request of a provider that makes accounts."""
    ask = urllib.request.Request(address, json.dumps(body).encode(), {"Authorization": "Bearer " + token, "Content-Type": "application/scim+json"}, method=method)
    with urllib.request.urlopen(ask, timeout=20) as answer:
        return answer.status, json.load(answer)


with sync_playwright() as pw:
    browser = pw.chromium.launch()

    admin, page = fresh(browser)
    sign_in(page, "morgan")
    page.goto(url + "/login")
    check("with no provider, the sign-in page offers a password alone", page.locator("a[href^='/login/sso/']").count(), 0)
    page.goto(url + "/settings/sign-in")
    page.fill("#id", "acme")
    page.fill("#name", "Acme")
    page.select_option("#kind", "oidc")
    page.fill("#issuer", provider)
    page.fill("#client", "portal-client")
    page.fill("#secret", "standin-secret")
    page.click("form.provider button.primary")
    page.wait_for_url(url + "/settings/sign-in?saved=added")
    page.fill("#id", "corp")
    page.fill("#name", "Corp")
    page.select_option("#kind", "saml")
    page.fill("#metadata", provider + "/saml/metadata")
    page.click("form.provider button.primary")
    page.wait_for_url(url + "/settings/sign-in?saved=added")
    check("the page lists both providers as in use", page.locator("tr[data-provider] .label.ok").count(), 2)
    check("and gives the address to hand the first", page.locator("tr[data-provider='acme'] code").first.inner_text(), url + "/login/sso/acme/back")
    check("the page fits its window", page.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth"), False)
    page.screenshot(path=os.path.join(shots, "providers.png"), full_page=True)

    context, page = fresh(browser)
    page.goto(url + "/login")
    check("the sign-in page has a button for each", [a.inner_text() for a in page.locator("a[href^='/login/sso/']").all()], ["Sign in with Acme", "Sign in with Corp"])
    page.screenshot(path=os.path.join(shots, "login.png"), full_page=True)
    context.close()

    for key, name, where in KINDS:
        button = "a[href='/login/sso/%s']" % key
        mine = "form.sso[data-provider='%s'] button" % key

        # Somebody the provider knows and no account is connected to.
        context, page = fresh(browser)
        page.goto(url + "/login")
        page.click(button)
        at_provider(page, where)
        page.wait_for_url(url + "/login/sso/%s/back?*" % key)
        check(name + ": a person no account is connected to is turned away", page.get_by_text("no account here that may sign in is connected").count(), 1)
        page.screenshot(path=os.path.join(shots, key + "-turned-away.png"), full_page=True)
        page.goto(url + "/")
        check(name + ": and is not signed in", page.url, url + "/login")
        context.close()

        # sam connects his account.
        context, page = fresh(browser)
        sign_in(page, "sam")
        page.goto(url + "/account")
        check(name + ": the account page offers to connect", page.locator(mine).inner_text(), "Connect to " + name)
        page.fill("form.sso[data-provider='%s'] input[name='current']" % key, "demo-password-123")
        page.click(mine)
        at_provider(page, where)
        page.wait_for_url(url + "/account?saved=sso")
        check(name + ": after going to the provider and back, the account is connected", page.locator(mine).inner_text(), "Disconnect from " + name)
        check(name + ": and the page says so", page.get_by_text("Your account is connected.").count(), 1)
        page.screenshot(path=os.path.join(shots, key + "-connected.png"), full_page=True)
        page.click("form[action='/logout'] button")
        page.wait_for_url(url + "/login")
        context.close()

        # A browser that has never been here signs in with the one button.
        context, page = fresh(browser)
        page.goto(url + "/login")
        page.click(button)
        at_provider(page, where)
        page.wait_for_url(url + "/")
        check(name + ": the button signs sam in and lands on the Dashboard", page.url, url + "/")
        page.goto(url + "/account")
        check(name + ": as sam", page.locator("a.who span").last.inner_text(), "sam")
        check(name + ": whose account page is shown, not the sign-in page", page.url, url + "/account")
        page.click(mine)
        page.wait_for_url(url + "/account?saved=sso-off")
        check(name + ": he disconnects", page.locator(mine).inner_text(), "Connect to " + name)
        context.close()

        context, page = fresh(browser)
        page.goto(url + "/login/sso/" + key)
        at_provider(page, where)
        page.wait_for_url(url + "/login/sso/%s/back?*" % key)
        check(name + ": and is turned away again", page.get_by_text("no account here that may sign in is connected").count(), 1)
        context.close()

    # The provider makes the account of the person it signs in.
    page = admin.pages[0]
    page.goto(url + "/settings/sign-in")
    row = page.locator("tr[data-provider='corp']")
    row.locator("summary", has_text="Accounts it makes").click()
    check("a new account gets the least role unless said", row.locator("select[name='role']").input_value(), "viewer")
    row.get_by_role("button", name="Let it make accounts").click()
    page.wait_for_selector("#scim-token")
    address, token = page.locator("#scim-address").inner_text(), page.locator("#scim-token").inner_text()
    check("the page gives the address and a token", (address, token[:7]), (url + "/scim/v2/corp", "pbscim_"))
    check("and still fits its window", page.evaluate("document.documentElement.scrollWidth > document.documentElement.clientWidth"), False)
    page.evaluate("document.querySelector('#scim-token').textContent = 'shown once'")
    page.screenshot(path=os.path.join(shots, "makes-accounts.png"), full_page=True)
    page.goto(url + "/settings/sign-in")
    check("the token is not shown again", page.locator("#scim-token").count(), 0)
    status, made = scim("POST", address + "/Users", token, {"userName": "robin@example.com", "externalId": os.environ.get("PB_SSO_SUBJECT", "subject-of-ann"), "displayName": "Robin Vale", "active": True})
    check("the provider makes an account", status, 201)

    context, page = fresh(browser)
    page.goto(url + "/login")
    page.click("a[href='/login/sso/corp']")
    at_provider(page, KINDS[1][2])
    page.wait_for_url(url + "/")
    page.goto(url + "/account")
    check("its person signs in with the button, the first time too", page.locator("a.who span").last.inner_text(), "Robin Vale")
    check("and is asked for no password, having none", page.locator("input[type=password]").count(), 0)
    check("nor offered to leave the one way in", page.get_by_role("button", name="Disconnect from Corp").count(), 0)
    page.screenshot(path=os.path.join(shots, "made-by-the-provider.png"), full_page=True)
    status, off = scim("PATCH", address + "/Users/" + made["id"], token, {"Operations": [{"op": "Replace", "path": "active", "value": "False"}]})
    check("the provider turns the account off", (status, off["active"]), (200, False))
    page.goto(url + "/account")
    check("and its browser is signed out", page.url, url + "/login")
    context.close()
    page = admin.pages[0]
    page.goto(url + "/accounts")
    check("the Accounts page says who keeps it", page.get_by_text("kept by corp").count(), 1)
    page.screenshot(path=os.path.join(shots, "accounts.png"), full_page=True)

    # As it was found.
    page.click("form[action='/accounts/robin/delete'] button")
    page.wait_for_url(url + "/accounts*")

    # A portal that takes no passwords. morgan connects, signs in through
    # the provider, and only then can turn them off.
    page.goto(url + "/account")
    page.fill("form.sso[data-provider='acme'] input[name='current']", "demo-password-123")
    page.click("form.sso[data-provider='acme'] button")
    at_provider(page, KINDS[0][2])
    page.wait_for_url(url + "/account?saved=sso")
    page.click("form[action='/logout'] button")
    page.wait_for_url(url + "/login")
    page.click("a[href='/login/sso/acme']")
    at_provider(page, KINDS[0][2])
    page.wait_for_url(url + "/")

    def passwords(choice):
        page.goto(url + "/settings")
        page.select_option("select[name='password_sign_in']", choice)
        page.locator("form[action='/settings'] button.primary").first.click()
        page.wait_for_url(url + "/settings?saved=1")

    passwords("off")
    context, other = fresh(browser)
    other.goto(url + "/login")
    check("without passwords, the sign-in page asks for none", other.locator("input[type=password]").count(), 0)
    check("and still has the providers' buttons", other.locator("a[href^='/login/sso/']").count(), 2)
    other.screenshot(path=os.path.join(shots, "login-no-passwords.png"), full_page=True)
    context.close()
    passwords("")
    page.goto(url + "/account")
    page.click("form.sso[data-provider='acme'] button")
    page.wait_for_url(url + "/account?saved=sso-off")

    for key, _, _ in KINDS:
        page.goto(url + "/settings/sign-in")
        page.click("tr[data-provider='%s'] summary" % key)
        page.click("tr[data-provider='%s'] form.inline-form button" % key)
        page.wait_for_url(url + "/settings/sign-in?saved=removed")
    page.goto(url + "/login")
    check("with the providers removed, the buttons are gone", page.locator("a[href^='/login/sso/']").count(), 0)
    check("the browser objected to nothing", faults, [])
    browser.close()

if fails:
    print("  %d FAILED" % fails)
    sys.exit(1)
print("  all passed")
