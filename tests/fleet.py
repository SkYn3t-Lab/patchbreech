#!/usr/bin/env python3
"""A made-up fleet for a portal, and a stopwatch for its pages.

  fleet.py load  <portal url> <portal data directory> <devices> <state directory>
  fleet.py pages <portal url> <state directory> [--times N] [--save DIR] [--limit MS] [--only NAME,...] [--except NAME,...]
  fleet.py agent <portal url> <state directory> [--times N] [--limit MS]

"load" signs in with the administrator token in the data directory, enrolls
the devices, and has each send one report: 300 pending updates, every
seventh a security fix that names a vulnerability, and 1500 installed
packages, the shape tests/storage.sh uses. With FLEET_SAME_VERSIONS=1 every
device needs the same version of each update, so the Patches page has 300
lines that each name every device; without it each device needs versions of
its own, so that page has 300 lines for each device. Every device also has
a version of its own of each installed package, which is the most a fleet
can cost; with FLEET_VARIANTS=N the devices share N sets of versions, of
what is installed and of what is pending, as machines built alike and
patched in turn do. It also makes a manual
tag on every tenth device, a job that covers every device (so one job has a
run for each), a policy, an account and an API key, and leaves what the
other two commands need in the state directory.

"pages" asks for every page, its filters, the spreadsheets and the API's
answers, each N times (5 unless said), and prints the middle time of each
in milliseconds. With --save it keeps the first answer to each in DIR. With
--limit it ends with status 1 when any middle time is above MS, naming
each such page and its time.

"agent" times the calls an agent makes (report, poll, result) while two
readers ask for the Devices and Patches pages in a loop. It changes the
state of the last device, which then has nothing queued.

Only the standard library. Nothing here is specific to one machine.
"""
import concurrent.futures, http.client, json, os, re, secrets, statistics, sys, threading, time, urllib.parse


def call(base, method, path, body=None, headers=None, timeout=300):
    """One request, never following a redirect. Returns status, headers, body, seconds."""
    u = urllib.parse.urlsplit(base)
    c = http.client.HTTPConnection(u.hostname, u.port, timeout=timeout)
    began = time.monotonic()
    c.request(method, path, body=body, headers=headers or {})
    r = c.getresponse()
    data = r.read()
    took = time.monotonic() - began
    c.close()
    return r.status, r, data, took


def form(fields):
    return urllib.parse.urlencode(fields, doseq=True), {"Content-Type": "application/x-www-form-urlencoded"}


def sign_in(base, fields):
    body, h = form(fields)
    status, r, _, _ = call(base, "POST", "/login", body, h)
    cookie = (r.getheader("Set-Cookie") or "").split(";")[0]
    if status != 303 or not cookie.startswith("pb_session="):
        sys.exit("fleet: could not sign in (status %d)" % status)
    return cookie


def csrf_of(base, cookie, page="/add"):
    _, _, data, _ = call(base, "GET", page, headers={"Cookie": cookie})
    m = re.search(r'name="csrf" value="([0-9a-f]+)"', data.decode())
    if not m:
        sys.exit("fleet: no form token on " + page)
    return m.group(1)


def post(base, cookie, csrf, path, fields):
    body, h = form(dict(fields, csrf=csrf))
    h["Cookie"] = cookie
    return call(base, "POST", path, body, h)


def report_of(n, same):
    v = 0 if same else n
    # s is what tells one device's installed versions from another's: its
    # own number, or one of FLEET_VARIANTS when that is set, which is then
    # also how many versions of an update the fleet needs between it.
    s = n
    variants = int(os.environ.get("FLEET_VARIANTS", "0") or 0)
    if variants > 0:
        s = n % variants
        v = 0 if same else s
    return {
        "hostname": "fleet-%04d" % n, "os": "linux", "arch": "amd64", "agent": "0.34.0", "interval": 30 * 86400, "providers": ["apt"],
        # An update is named as the installed package it is for, so that
        # the pages which set the two side by side have something to find.
        "updates": [{"provider": "apt", "name": "package-%04d" % i, "current": "1.%d" % v, "target": "2.%d" % v, "security": i % 7 == 0,
                     "cves": ["CVE-2026-%04d" % i] if i % 7 == 0 else []} for i in range(300)],
        "asset": {"maker": "Made Up", "model": "M%d" % n, "serial": "S%05d" % n, "system": "Ubuntu 24.04.4 LTS", "system_id": "ubuntu", "version": "24.04",
                  "cores": 4, "memory_mb": 8192, "disks": [{"name": "sda", "gb": 100}],
                  "nets": [{"name": "eth0", "mac": "02:00:00:00:%02x:%02x" % (n // 256, n % 256), "addrs": ["198.51.%d.%d/24" % (100 + n // 250, n % 250 + 1)]}]},
        "software": [{"kind": "apt", "name": "package-%04d" % i, "version": "1.%d-%d" % (i, s)} for i in range(1500)],
    }


def load(base, data, count, state):
    os.makedirs(state, exist_ok=True)
    same = os.environ.get("FLEET_SAME_VERSIONS", "") == "1"
    token = open(os.path.join(data, "admin-token")).read().strip()
    cookie = sign_in(base, {"with": "token", "token": token})
    csrf = csrf_of(base, cookie)
    open(os.path.join(state, "session"), "w").write(cookie)

    # An account, because only an account has API keys.
    password = secrets.token_hex(16)
    post(base, cookie, csrf, "/accounts", {"name": "fleet", "role": "admin", "password": password})
    mine = sign_in(base, {"name": "fleet", "token": password})
    reads = {"p_" + area: "read" for area in ("devices", "jobs", "inventory", "vulnerabilities", "tags", "activity", "overview")}
    _, _, page, _ = post(base, mine, csrf_of(base, mine, "/account"), "/account/keys", dict(reads, label="fleet", where="all", ends="never"))
    key = re.search(r'<pre class="once">(pb_[0-9a-f_]+)<', page.decode())
    if not key:
        sys.exit("fleet: the account page showed no new API key")
    open(os.path.join(state, "key"), "w").write(key.group(1))

    def join(n):
        _, _, page, _ = post(base, cookie, csrf, "/add", {})
        enroll = re.search(r'data-token="([0-9a-f]+)"', page.decode()).group(1)
        _, _, who, _ = call(base, "POST", "/api/v1/enroll", json.dumps({"token": enroll, "hostname": "fleet-%04d" % n}), {"Content-Type": "application/json"})
        who = json.loads(who)
        bearer = who["id"] + "." + who["secret"]
        status, _, _, took = call(base, "POST", "/api/v1/report", json.dumps(report_of(n, same)), {"Content-Type": "application/json", "Authorization": "Bearer " + bearer})
        if status != 200:
            sys.exit("fleet: device %d's report was answered %d" % (n, status))
        return n, bearer, took

    began = time.monotonic()
    with concurrent.futures.ThreadPoolExecutor(int(os.environ.get("FLEET_AT_ONCE", "4"))) as pool:
        joined = sorted(pool.map(join, range(1, count + 1)))
    with open(os.path.join(state, "devices"), "w") as f:
        for n, bearer, _ in joined:
            f.write("%s fleet-%04d\n" % (bearer, n))
    json.dump(report_of(count, same), open(os.path.join(state, "report.json"), "w"))
    print("fleet: %d devices enrolled and reported in %.0f seconds; the slowest report took %.2f seconds" % (count, time.monotonic() - began, max(t for _, _, t in joined)))

    post(base, cookie, csrf, "/tags", {"name": "ring-a", "kind": "manual"})
    for n, bearer, _ in joined:
        if n % 10 == 0:
            post(base, cookie, csrf, "/devices/%s/tags" % bearer.split(".")[0], {"tag": "ring-a"})
    made = {}
    for name, fields in (("job", {"title": "Check every device", "tag": "linux", "mode": "none", "pre_refresh": "1", "when": "now"}),
                         ("policy", {"title": "Security fixes weekly", "tag": "linux", "mode": "security", "policy": "1", "cron": "0 3 * * 0", "min_age": "0"})):
        status, r, body, _ = post(base, cookie, csrf, "/jobs", fields)
        where = r.getheader("Location") or ""
        if status != 303 or not where.startswith("/jobs/"):
            sys.exit("fleet: the %s was not made (status %d): %s" % (name, status, body.decode()[:200]))
        made[name] = where[len("/jobs/"):]
    made["device"] = joined[0][1].split(".")[0]
    json.dump(made, open(os.path.join(state, "made.json"), "w"))


def pages_of(state):
    m = json.load(open(os.path.join(state, "made.json")))
    d, job, policy = m["device"], m["job"], m["policy"]
    web = [
        ("dashboard", "/dashboard"), ("dashboard of a year by group", "/dashboard?days=365&by=ring"), ("devices", "/"),
        ("devices second page", "/?from=500"), ("devices by pending", "/?sort=pending"), ("devices of a tag", "/?tag=ring-a"),
        ("device", "/devices/" + d), ("device security", "/devices/%s?show=security" % d), ("device ready", "/devices/%s?show=ready" % d),
        ("device routine", "/devices/%s?show=impact:routine" % d), ("device kind", "/devices/%s?show=kind:apt" % d),
        ("device search", "/devices/%s?q=package-01" % d), ("device tick all", "/devices/%s?tick=all" % d),
        ("patches", "/patches"), ("patches routine", "/patches?impact=routine"), ("patches restart", "/patches?impact=restart"),
        ("patches hands", "/patches?impact=hands"), ("patches restart-hands", "/patches?impact=restart-hands"),
        ("patches tick all", "/patches?tick=all"), ("patches tick security", "/patches?tick=security"),
        ("vulnerabilities", "/vulnerabilities"), ("vulnerabilities search", "/vulnerabilities?q=cve-2026-0007"),
        ("vulnerabilities rated", "/vulnerabilities?rated=not+rated"), ("vulnerabilities device", "/vulnerabilities?device=" + d),
        ("inventory", "/inventory"), ("inventory search", "/inventory?q=s00012"),
        ("software", "/inventory/software"), ("software search", "/inventory/software?q=package-0007"),
        ("software kind", "/inventory/software?kind=apt"), ("software device", "/inventory/software?device=" + d),
        ("jobs", "/jobs"), ("job", "/jobs/" + job), ("job queued", "/jobs/%s?state=queued" % job), ("job second page", "/jobs/%s?from=100" % job),
        ("new job", "/jobs/new"), ("policies", "/policies"), ("policy", "/jobs/" + policy),
        ("end of support", "/support"), ("software rules", "/rules"), ("reports", "/reports"),
        ("tags", "/tags"), ("activity", "/activity"), ("logs", "/logs"), ("logs search", "/logs?q=no-such-line-anywhere"),
        ("scripts", "/scripts"), ("settings", "/settings"), ("accounts", "/accounts"), ("add", "/add"),
        ("patches.csv", "/patches.csv"), ("dashboard.csv", "/dashboard.csv?days=365"), ("inventory.csv", "/inventory.csv"), ("software.csv", "/inventory/software.csv"), ("vulnerabilities.csv", "/vulnerabilities.csv"),
    ]
    api = [
        ("api overview", "/api/v2/overview"), ("api numbers", "/api/v2/numbers?days=365"), ("api devices", "/api/v2/devices"), ("api device", "/api/v2/devices/" + d),
        ("api device software", "/api/v2/devices/%s/software" % d), ("api patches", "/api/v2/patches"), ("api patches by count", "/api/v2/patches?devices=count"),
        ("api software", "/api/v2/software?name=package-0007"), ("api vulnerabilities", "/api/v2/vulnerabilities"), ("api vulnerabilities by count", "/api/v2/vulnerabilities?devices=count"),
        ("api vulnerabilities rated", "/api/v2/vulnerabilities?rated=not+rated"), ("api jobs", "/api/v2/jobs"), ("api job", "/api/v2/jobs/" + job),
        ("api policies", "/api/v2/policies"), ("api tags", "/api/v2/tags"), ("api activity", "/api/v2/activity"),
    ]
    return web, api


def option(args, name, default=None):
    if name in args:
        return args[args.index(name) + 1]
    return default


def pages(base, state, args):
    times = int(option(args, "--times", "5"))
    save, limit, only = option(args, "--save"), option(args, "--limit"), option(args, "--only")
    leave = option(args, "--except")
    cookie = open(os.path.join(state, "session")).read().strip()
    key = open(os.path.join(state, "key")).read().strip()
    web, api = pages_of(state)
    if save:
        os.makedirs(save, exist_ok=True)
    slow = []
    print("%-28s %8s %8s %8s %10s" % ("page", "middle", "fastest", "slowest", "bytes"))
    for name, path in web + api:
        if only and name not in only.split(","):
            continue
        if leave and name in leave.split(","):
            continue
        headers = {"Authorization": "Bearer " + key} if path.startswith("/api/") else {"Cookie": cookie}
        took, size = [], 0
        for i in range(times):
            try:
                status, _, body, t = call(base, "GET", path, headers=headers)
            except (OSError, http.client.HTTPException) as e:
                # The portal went away while it was asked, or before.
                sys.exit("fleet: %s (%s) got no answer: %s" % (name, path, e))
            if status != 200:
                sys.exit("fleet: %s (%s) was answered %d" % (name, path, status))
            took.append(t * 1000)
            size = len(body)
            if save and i == 0:
                open(os.path.join(save, name.replace(" ", "_")), "wb").write(body)
        middle = statistics.median(took)
        print("%-28s %8.0f %8.0f %8.0f %10d" % (name, middle, min(took), max(took), size))
        sys.stdout.flush()
        if limit and middle > float(limit):
            slow.append("%s took %.0f ms, and the limit is %s ms" % (name, middle, limit))
    for line in slow:
        print("SLOW  " + line)
    return 1 if slow else 0


def agent(base, state, args):
    times = int(option(args, "--times", "20"))
    limit = option(args, "--limit")
    cookie = open(os.path.join(state, "session")).read().strip()
    bearer = open(os.path.join(state, "devices")).read().split("\n")[-2].split(" ")[0]
    report = open(os.path.join(state, "report.json")).read()
    h = {"Content-Type": "application/json", "Authorization": "Bearer " + bearer}
    stop = threading.Event()
    read = [0]

    def reader(path):
        while not stop.is_set():
            call(base, "GET", path, headers={"Cookie": cookie})
            read[0] += 1

    readers = [threading.Thread(target=reader, args=(p,)) for p in ("/", "/patches")]
    for t in readers:
        t.start()
    took = {"report": [], "poll": [], "result": []}
    try:
        for _ in range(times):
            status, _, _, t = call(base, "POST", "/api/v1/report", report, h)
            if status != 200:
                sys.exit("fleet: the report was answered %d" % status)
            took["report"].append(t * 1000)
            status, _, body, t = call(base, "POST", "/api/v1/poll", '{"caps":{}}', h)
            if status != 200:
                sys.exit("fleet: the poll was answered %d" % status)
            took["poll"].append(t * 1000)
            for task in json.loads(body)["tasks"]:
                status, _, _, t = call(base, "POST", "/api/v1/result", json.dumps({"id": task["id"], "state": "done", "results": []}), h)
                took["result"].append(t * 1000)
    finally:
        stop.set()
        for t in readers:
            t.join()
    slow = []
    print("%-28s %8s %8s %8s   while %d pages were read" % ("call", "middle", "fastest", "slowest", read[0]))
    for name in ("report", "poll", "result"):
        if not took[name]:
            continue
        middle = statistics.median(took[name])
        print("%-28s %8.0f %8.0f %8.0f" % (name, middle, min(took[name]), max(took[name])))
        if limit and middle > float(limit):
            slow.append("a device's %s took %.0f ms while pages were being read, and the limit is %s ms" % (name, middle, limit))
    for line in slow:
        print("SLOW  " + line)
    return 1 if slow else 0


if __name__ == "__main__":
    a = sys.argv[1:]
    if len(a) >= 5 and a[0] == "load":
        sys.exit(load(a[1].rstrip("/"), a[2], int(a[3]), a[4]))
    if len(a) >= 3 and a[0] == "pages":
        sys.exit(pages(a[1].rstrip("/"), a[2], a[3:]))
    if len(a) >= 3 and a[0] == "agent":
        sys.exit(agent(a[1].rstrip("/"), a[2], a[3:]))
    sys.exit(__doc__)
