# Features: done and planned

The goal is one program that finds and applies every kind of update every
device receives, run from one portal. This list was gathered from the
published documentation of existing update tools and written in our own
words. No code from any of them is used. `ARCHITECTURE.md` describes how
the parts fit together.

Status: **done** is implemented and tested, **next** is the following piece
of work, **planned** is intended, **undecided** needs a decision first.

## 0. Portal and agents

| Feature | Status |
|---|---|
| One binary that is portal, agent and standalone updater | done |
| Every update type as a provider with the same operations (present and scan today, apply next) | done |
| Agent enrolment with a one-time token and a per-device secret, stored only as a hash | done |
| Agents connect outward only; nothing listens on a patched machine | done |
| Portal: every device, what is pending on it, when it last reported, whether it has gone quiet | done |
| Portal: end one device's access without touching the others | done |
| Portal: usable on a phone, every page works without scripts (the one script places a profile picture), nothing loaded from elsewhere | done |
| Portal: ten colour themes drawn from the banner, each with a dark and a light version, chosen on the account page and kept with the account; contrast of every colour pair measured by the tests | done; `tools/browser-test.sh` in Chromium. Not proved: other browsers, distinctness for colour-blind readers |
| Check a device for updates on demand | done |
| Install chosen updates, security fixes only, or everything, from a device's page | done |
| Jobs: targets by device and by tag, with tags to leave out | done |
| Jobs: up to five actions before and after (refresh package lists, run a script) | done |
| Jobs: choose updates by security, by name pattern, by kind, or all | done |
| Jobs: now, once at a set time, or on a recurring schedule; enable, disable, run by hand, copy, delete | done |
| Jobs: a window after which a device no longer starts the work | done |
| Jobs: stop or carry on after a failure; retry failed updates | done |
| Jobs: restart never, if required, or always, with the device's consent | done |
| Results per device and per step, with each update's old and new version and each script's output | done |
| An update counts as installed only when a fresh scan no longer lists it | done |
| Script library for sh and PowerShell; a script can cancel the job | done |
| Scripts and restarts run only on devices whose agent allows them | done |
| Manual tags and dynamic tags with rules; a default set of dynamic tags | done |
| Catalogue of every pending update and the devices that need it | done |
| Activity log of operator changes, job starts and results | done |
| Logging for troubleshooting, the same in the portal, the agent and the gateway: levels, a file for each day kept for three months unless set otherwise, every command an agent runs with its duration and what a failed one printed, every request with its status and where it came from, refused sign-ins, and credentials cut out of every line. Agents send their log to the portal, which keeps each device's by day; admins read the portal's log and any device's on the Logs page | done; `tests/logging.sh` |
| Inventory: every device as an asset (maker, model, serial number, guest or not, system, kernel, firmware, processor, memory, disks, network interfaces and addresses, last start) and every installed package with its version, read by the agent with each scan, locally or over SSH; pages that search both across devices, one line for each piece of software with the versions in use; spreadsheets of both | done; `tests/inventory.sh`. Read for real on Ubuntu; the FreeBSD, Alpine, OpenWrt and Windows readings are listed below as each is proved |
| Inventory of what is installed inside each running container (system and packages: apt, rpm, apk, pacman, opkg), read through the container engine without changing the container | done in the agent, proved against seven systems' own package managers on a real engine. Not proved: engines other than Docker, Podman |
| Containers page: the running containers of every device, each with its image, the system it is built on and its version, how many packages are inside and when it was read; those that could not be read, with the reason; one container's packages and versions; filters by device, by system and by text, a package's name included; a spreadsheet; a link from each device's page. It lists what is installed and does not judge it | done; `tests/containers.sh`, with a real agent reading real containers built on Alpine and Ubuntu, one with no shell and one paused, each count checked against the container's own package manager, and in a real browser by `tools/browser-test.sh`. In the API as `GET /api/v2/containers` and, with the packages inside each, `GET /api/v2/devices/{id}/containers` |
| Policies: jobs that stand and patch by themselves on a schedule, with a wait of some days after an update first appears on a device, names never to install, and optional approval before each run; a page that shows what each would install if it ran now, device by device, and what it would leave and why | done; `tests/policies.sh`. The schedule and the approval have run on a real portal; waiting days has only been tested, not watched over real days |
| A mark on every pending update saying what installing it takes: routine, a restart, may need a person, or both, from a table of stated rules and with the reason. Shown on the Patches page, each device's page and the spreadsheet; a filter on both pages; dynamic tags by it; and a setting on a job to install only the routine ones or only those needing no person, which an agent too old to know it answers by installing nothing. A narrowed job tries its choice first, on apt, dnf, zypper, apk, opkg and pkg, and leaves whatever would bring with it as a dependency an update the narrowing rules out | done; `tests/impact.sh`. Proved on real machines with a dependency that really would have come along on apt, dnf and apk; on zypper and pkg the trial ran and had nothing to avoid; opkg only in a system image. |
| On Windows the restart in that mark comes from Windows Update's own record of each update, and from its title only where the record says nothing | done; from the records of fifteen installed updates on Windows 11. Not proved: an update that is pending |
| An API for other programs under `/api/v2`: keys made on one's own account page, kept as hashes, made with a level (no access, read, read and write) in each of ten areas, for every device, tagged devices or devices chosen by name, with a last day from presets, unchangeable once made, acting with their owner's role and under their name; reading devices, updates, software, patches, jobs, policies, tags, the overview and the activity record; checking, installing and restarting a device, and making, running, approving and enabling jobs and policies | done; `tests/api.sh`, `docs/API.md` |
| The API answers a list a page at a time: 500 items unless `?limit=` says otherwise (1 to 5000), the whole list's size in `X-Total-Count`, the next page named in a `Link` header, the body unchanged | done for devices, a device's software, software by name, vulnerabilities, patches, jobs, policies, tags, the activity record, and the lists inside the answers about security settings and containers; `tests/api.sh`. For every list but the activity record the portal still makes the whole list before cutting a page from it |
| Every spreadsheet holds what its page's filters leave: the page's link carries the search and the filters and says how many lines the sheet will hold where a line is what the page counts; all of what matches, not only the lines the page shows; written line by line. The Devices page has one | done for Devices, Patches, Vulnerabilities, Inventory, Software, Security settings, Containers and Activity, each proved by a unit test that the sheet's lines are the filter's |
| The activity record searched and read a page at a time: by what was done, by who did it, from a day to a day; a hundred lines a page with the older ones a click away; a count of what the search found; the same in the API; a spreadsheet of what was found. Every line that is kept can be reached, where the page used to show the newest 500 and nothing before them. It is read from the database for each request and never held whole | done; a unit test walks 230 lines page by page and finds no gap and no line twice, and `tests/accounts.sh` and `tests/api.sh` search the record of a real portal. Not done: a search of many millions of lines reads every line in the days asked for |
| The Logs page searched: a piece of text looked for in the whole of a day's log, whatever its size, at the level chosen or above, with how many lines hold it and the newest 5000 of them; the lines held now searched the same way; one device's log found by a piece of the device's name, looking at thirty devices at most instead of at every device there is | done; a unit test searches a day of 6000 lines, and `tests/logging.sh` a real portal's log. Not done: a search across several days at once; the logs are files, a day each, and are read line by line |
| A page of one's own behind one's name: the name to be shown by, email address, a picture (the middle square of an uploaded PNG, JPEG or GIF, decoded and written out again at a fixed size, or initials on a colour), the theme (dark, light or the same as the device, kept with the account), password, second factor, and the browsers one is signed in on with a button to sign out of the others | done; `tests/accounts.sh` |
| Signing in with an account's name or its email address, which no two accounts may share; a switch on the sign-in page between an account and the administrator token; a "remember me" box that keeps an account signed in for thirty days unless set otherwise, and never the token | done; `tests/accounts.sh` |
| Settings page for admins: how long logs and the activity record are kept, how much the portal and the agents write out, how often agents scan, how long a session and an enrolment token last, when sign-ins pause, when a silent device is given up on, how long finished runs are kept. Every value checked against its bounds, in force at once with no restart, recorded with who changed it, and able to be put back to its default | done; `tests/settings.sh` |
| Choose updates in a job by picking them from the catalogue; take the list from another job's last run | next |
| Uninstall and roll-back jobs for packages | planned |
| Install or remove named software as a job action | planned |
| Jobs for devices that join later or come back after being away | planned |
| Run a second job only if enough of the first one's actions succeeded | planned |
| Dashboards page: how the fleet has stood and what was done, day by day, over 30, 90 or 365 days. Patched over time (the part of the reporting devices that is up to date, and the part with no security fix pending); time to patch (every update that left a device's list, by its publisher's rating and by how long it had waited: within a day, 3, 7, 14, 30, 90 days or longer, with the mean, the longest and the part within a week); exposure (published vulnerabilities with a fix waiting, those rated critical or important, devices with one, updates and security fixes pending, devices waiting for a restart); work done (runs by how they ended, updates installed and failed, restarts begun); the fleet (devices, reporting, gone silent); and up to date by tag of a group, then and now, with a small line for each tag. The portal keeps a number for each day under a name (schema step 11): how things stood is written every quarter of an hour so a past day holds how it ended, and how much happened is added in the same change that records the thing itself. Today is shown as things stand now. A day the portal did not count breaks the line: nothing is drawn across it. The charts are drawings the server writes, so the page needs no script. The same numbers come as a spreadsheet and from the API (`GET /api/v2/numbers`), and a backup carries them | done; unit tests of the counting, the drawing and the page; the writing, the reading and a backup's round trip on a real server (`TestPgLiveStoreNumbers`, `TestPgLiveStoreBackup`); `tools/browser-dashboards.py` reads the page in a real browser against 120 made-up days, at a phone's width, with scripts off and in every palette. Not done: nothing is known of the days before the portal first ran a version with this page; an update that left a list is counted alike whether it was installed, withdrawn by its publisher or removed with what it was for; numbers by tag are kept for tags of a group only, the 200 with the most devices; a dashboard is not mailed and cannot be arranged |
| The count of vulnerabilities made by the database: how many published vulnerabilities have a fix waiting, how they are rated, on how many devices and in how many updates. The Overview page and the numbers kept of each day need those numbers and no list, and working them out from every device's list was, on a large fleet, millions of rows read into the portal whenever a device had changed | done; `TestPgLiveStoreVulnCounts` holds the database's count equal to the one made from the lists on a real server, over lists with every case in them and again after they change. Not done: the Vulnerabilities page itself, its spreadsheet and the API's list still work from every device's list, because they name each device and each update; not measured on a large fleet yet |
| Email or chat message when a job starts and finishes | planned |
| Spread start times at random inside the window; download ahead of the window | planned |
| A message and countdown to the signed-in user before a restart, with deferral | planned |
| Import a device list from a file | planned |
| Overview page: how many devices are up to date, have updates or security fixes pending, need a restart or have stopped reporting; pending updates by kind and by system; the devices with most pending; how the last week's work went | done |
| Jobs from the Patches page: tick updates and install them at once on every device that needs them, or open the job form with them and those devices filled in | done |
| Report to download: every pending update on every device as a file a spreadsheet opens, with cells that a spreadsheet would read as formulas made plain | done |
| Reports sent on a schedule, and progress towards a goal with a due date | planned |
| Roll-out across a job's devices: all at once, one first and then the rest, or one at a time, stopping at the first device that does not finish cleanly | done |
| Roll-out in larger steps (a share of the devices at a time) and a wait between steps | planned |
| Agentless devices over SSH: an agent scans and patches what cannot run an agent; each appears as its own device, with jobs handed to the agent | done |
| Agentless devices with only a management interface (web or SNMP), and Windows devices over remote management | planned |
| Agents for Linux and Windows | done |
| Agents for FreeBSD and OpenWrt | done |
| Agent for macOS (the program builds for it; its update types are not written) | planned |
| Gateway: a proxy that agents reach the portal and package repositories through, for devices with no direct internet; keeps package files fetched over plain HTTP, within a size limit; limits on which clients may use it and where they may go | done |
| Gateway mirror: a repository that is HTTPS only is given to machines as an address on the gateway, which fetches it over HTTPS itself and keeps the package files | done |
| Gateway registry mirror: container engines pull through the gateway, which fetches each layer and manifest once, keeps it by digest and checks it before keeping and before serving; tags are checked with the registry on every pull; Docker Hub through Docker's `registry-mirrors`, any listed registry through containerd's `hosts.toml` | done; `tests/mirror.sh`, with Docker Hub and registry.k8s.io. Not proved: a private image with a real login, the other registries on the default list, large layers |
| Security settings: 56 checks on every scan of a Linux machine (SSH, accounts, file ownership, kernel, network, firewall, time, updates, auditing, mounts), each passed, failed, not applicable or could not be checked, with what was found and how to fix it; patchbreech's own checks, not a published benchmark's | done on the machine; proved on Ubuntu, Rocky, openSUSE and Alpine against other tools. Not proved: a firewall that passes (no test machine has one on), Arch, Debian |
| Security settings on Windows (46 checks) and FreeBSD (50), in the same shape as the Linux ones | done on the machine; proved on Windows 11 Pro as an administrator and as the system account, and on FreeBSD 15. Not proved: Windows Server, a domain member, Windows in a language other than English, FreeBSD 14, a Windows device reached over SSH |
| Security settings page: every result counted across devices, each check with the devices it failed on and the devices that could not check it, the most failed first, each device with its counts, and for one device every check with its result, what was found and how to put it right; filters by result, device and words; a spreadsheet of every result; a count and a link on each device's page; read with the Inventory permission | done; `tests/security-settings.sh`, which also shows a real scan of the machine it runs on (the 56 Linux checks, on Ubuntu), and in a real browser by `tools/browser-test.sh` at a desk's and a phone's width, in two themes and with scripts off. Not proved: real Windows or FreeBSD results on the page (their shape is the same, and made-up ones are shown), more than a few devices, other browsers. In the API as `GET /api/v2/security-settings` |
| End of support for Ubuntu, Debian, RHEL, Rocky, AlmaLinux, Fedora, SLES, openSUSE Leap, Alpine, FreeBSD, OpenWrt, Windows 10, 11 and Server, each date read from its publisher's page; Arch and Tumbleweed as rolling. Software rules: must not be installed, must be installed, at least a version (apt, rpm, apk), with version orders checked against dpkg, rpm and apk on real machines over 2630 pairs | the end dates have a page, End of support, under the Inventory permission: every device with the system it was placed as, whether support has ended, ends within 180 days, runs on or is not known, the date, the days left, the longer support its publisher offers and the publisher's own page; what ended first, the longest ago first; chips by state, a search, pages, a spreadsheet, a saved view and a scheduled report. The Overview page counts the devices whose support has ended and leads to them. Unit tests of the order on a fixed day and of the page. Not done: not yet in a real browser; the 180 days cannot be changed. The software rules have a page too, Software rules: an administrator who may change the settings makes a rule (a package by kind and name, with * and ?, that must not be installed, must be installed, or must be at least a version, on every device or the devices of one tag) and deletes it; whoever reads the inventory sees every rule with how many devices it holds for, how many break it and how many could not be checked, opens one for the devices and packages it found, what breaks it first, and downloads that as a spreadsheet. A rule is checked from the database: the names that fit its pattern are found in the count the database keeps for each version of each package, and the devices that have them come through the index by name, so no check reads the fleet's software whole; a check reads fifty thousand installed packages at most and says so when a pattern fits more. A portal has a hundred rules at most. They are step 5 of the database and are in a backup. Unit tests of every kind of rule, the counts, the page, the spreadsheet and who may do what. Not done: not yet run against a real database or in a real browser; every rule is checked again for each request, which at a large fleet wants its results kept; a rule cannot be changed, only deleted and made again; version order for pacman, opkg, pkg and Windows programs |
| PostgreSQL client on the standard library: TLS, SCRAM-SHA-256, parameters only, transactions, cancellation, a pool that survives a server restart | done; `tests/postgres.sh`, on PostgreSQL 14, 16 and 18 |
| The portal keeps its state in PostgreSQL: tables made at start, one writing portal to a database, a change that cannot be saved undone and its maker told, and the one change whose commit lost its answer told that nobody can tell whether it was saved, which the database settles when it returns, 503 while the database is away, a folder of files from an earlier version read in once, `portal backup` and `portal restore`, `sslmode=require` refused on its own | done; `tests/storage.sh` and `tests/dbserver.sh`, against a server that is stopped under load, cut off for a minute and reached over TLS, and every other test of the portal runs on it. Not proved: more than 200 devices, a database on another machine than the portal's |
| Pickers for lists too long to show: on the form for a job or a policy, the devices, the tags and the tags to leave out are each chosen in a picker once there are more than thirty of them. It shows what is chosen with a count, a box to search in, and the matches in a pane that scrolls, fifty at a time. With scripts on, a small script of the portal's own asks for the matches while you type; with scripts off, the Search button shows the form again with the matches, nothing saved and nothing typed lost. What is chosen is sent as the tick boxes it always was. Thirty or fewer are still shown whole. A page narrowed to one device, Containers and Security settings, lists every device to choose from up to thirty; beyond that it takes part of a name, narrows to the one device that has it and lists the matches when several do, with no script | done for the job and policy form, for a device's own manual tags, and for the form that makes an API key, which shown again after a search or a refusal now also keeps everything that was typed and chosen, where it used to start empty; unit tests without a script, and `tools/browser-z-pickers.py` in a real browser with scripts on and off, by keyboard, and at a phone's width, with the browser's console checked for anything the content policy refused. The two device filters have a unit test of both pages at forty devices and no test in a browser, being plain HTML. |
| Tags in groups: a tag's name may have one colon in it, and what stands before it is the tag's group, so `site:berlin` and `site:paris` are both in the group `site`. The Tags page has a chip for each group with how many tags it holds, the largest first and thirty at most, one for the tags in no group, and a search by part of a name; it shows three hundred tags at a time and says how many there are. What each tag is on is counted in one pass over the devices, whatever the number of tags. A tag in a group is a tag like any other everywhere else: on a device, in a job, in a rule, in an API key, in the address of the Devices page | done; unit tests of what a name may be and of the page at 351 tags, and `tools/browser-zz-many.py` makes tags in a group and narrows the page to it in a real browser. Not done: the pickers do not show groups, though searching one for `site:` finds a group's tags. The API names each tag's group and answers for one group with `?group=` |
| Lists read through a page at a time: the Devices, Patches, Inventory, Software, Vulnerabilities, Security settings, Containers and Tags pages showed their first few hundred lines and said a search reaches the rest. They now have Previous and Next, say which lines of how many are shown, and keep the search and filters from page to page. Ticking on the Devices and Patches pages ticks the page it was pressed on. The Devices page can be put in another order by its column headings: by name, the one silent longest first, the most updates pending first, or the most security fixes pending first, and a saved view keeps the order | done for those eight, the Software page reading each page of names from the database; unit tests that every line is on exactly one page and that an address beyond the end is the beginning, and `tests/speed.sh` turns the Patches page. The devices a policy covers, on its own page, are turned too. Not done: only the Devices page can be put in another order; the pages still work the whole list out for every request, which is the portal's memory and not this |
| Saved views: a page that lists things and has been narrowed, by a search, a tag, a rating or another filter, offers to save what it shows under a name. The view is then a chip above that page, for whoever saved it, and is marked while the page shows exactly it. Its owner may share it, and then everybody who can open that page is offered it, with whose it is; sharing is in the activity record. The account page lists a person's views, each with a button to share it, stop sharing it or remove it. A view keeps only what its page understands, never where a list was turned to or what was ticked; an account keeps fifty; the administrator token, being no account, keeps none. Views are part of a backup, and of a folder of files read in. They are step 3 of the database | done; unit tests of saving, replacing, sharing, removing, every refusal and what another account sees, and the storage tests carry a shared view through the database. `tools/browser-zz-many.py` saves a view, opens it from its chip, shares it and removes it in a real browser. Not done: a view cannot be renamed, only saved again and the old one removed; the API does not list views |
| Reports made on a schedule: a report is the spreadsheet of a page that lists things (devices, patches, vulnerabilities, security settings, the inventory, software, containers, the activity record), whole or as one of your saved views narrows it, made every day, every week on a day, or every month on a day, at an hour of the portal's clock, and kept in the portal, the newest fourteen unless you say, sixty at most. The Reports page lists every report with when it is made next and what it made, each to download, and a button makes one at once. A report is made as its owner would be shown the page at that moment, by the portal asking its own page in the owner's name: it holds what its owner may see and nothing else, and an owner who has lost the permission or the account gets a report that says so and holds nothing. What a report made is handed only to those who may see the page it is of. Reports have an area of their own in a role: read to see and download, write to set up one's own; whoever manages accounts may remove anybody's. An account has twenty at most; the administrator token, being no account, has none. Reports and what they made are in a backup; they are step 4 of the database | done; unit tests of the schedule, of making, keeping, downloading, every refusal and who is shown what, `tests/reports.sh` end to end on a real database, and a browser test of the page. A report can mail its owner when it is made (the row on mail says how). Not done: a report cannot be changed, only removed and set up again; the hour is the portal's own clock and not each person's |
| The Overview page counts by a group of tags: for one group, chosen from the groups there are, each tag of it with the devices that carry it, how many of those have a security fix pending, and their pending updates, the tag with the most pending first and fifty at most. Each tag leads to its devices on the Devices page, and each system in the count by system does too. Only devices that report are counted, as everywhere on the page, and a device with two tags of a group is counted under both | done; a unit test of the counts, the order and the links. `tools/browser-zz-many.py` reads the table in a real browser and follows a tag to its devices. Not done: counts by something other than a tag's group or the system |
| A job's runs at a glance: its page counts the runs by how they stand, what failed first, then what is under way, then what is over, each count a chip that narrows the list to that state. The list shows a hundred runs at a time with Previous and Next, and a search by device name counts and lists only what it finds | done; a unit test at 250 runs in four states. Not done: the chips have not been pressed in a real browser, where only a job with ten runs in one state was opened; the counts are worked out from every run for every request |
| Work on many devices at once, from the Devices page: tick devices, or tick one box for all that the page's search and tag leave whether the page shows them or not, then check them for updates, which starts at once as one job, open the job form with them filled in, which saves nothing, or put a manual tag on them or take it off. Each button asks for its own permission and a role without any of them sees no tick boxes. A device whose access has ended is never among them. It names two thousand devices at a time and says so when asked for more; all the devices of one tag, with nothing searched for, are aimed at by the tag and may be any number. Putting a tag on many and taking it off are in the activity record as one line each | done; unit tests of every button, of every refusal, of what a role that only reads is offered, and of the limit. `tools/browser-zz-many.py` ticks devices and tags them, takes a tag off all that match, checks all that a search leaves and opens the job form for two, in a real browser and at a phone's width. Not done: no button installs or restarts on many devices straight from this page, which goes through the job form; ending the access of many at once is not offered |
| A measurement of what a fleet costs: `tests/scale.sh` fills a portal with a chosen number of made-up devices and prints the load rate, the portal's memory, the database's size and rows, the time of every page slowest first, a device's calls meanwhile, and the time to start again; then what a million would come to by arithmetic | built; run on a machine with two processors and 4 GB. At 2000 devices that each have versions of their own, the most a fleet can cost: 7 first reports a second, 44 MB of memory after loading and 638 MB after every page was read, a database of 1334 MB, a policy's page 0.65 seconds, the Software page 0.3 seconds, the two largest spreadsheets 3.6 and 12 seconds, everything else under 150 ms, 12 seconds to start again, holding 40 MB. At 5000 devices that share 20 sets of versions (`FLEET_VARIANTS`), as machines built alike do: 77 MB after loading and 353 MB after every page, a database of 2039 MB, every page under 700 ms, the two largest spreadsheets 9 and 47 seconds, 37 seconds to start again, holding 50 MB. While the portal kept every device's list of pending updates in memory the same two fleets cost 578 MB and 1383 MB after loading. 5000 devices that each have versions of their own have not been measured since. At 10,000 devices that share 20 sets of versions: 6 first reports a second, 134 MB after loading and 558 MB after every page, a database of 4 GB, a policy's page 0.7 seconds and every other page under 0.4, the API's list of patches 2.2 seconds for a page of 19 MB, the two largest spreadsheets 18 and 114 seconds (538 and 551 MB), 97 seconds to start again, holding 86 MB. One load of three at that size stopped with the portal refusing a report, for a reason not yet found; the measurement now prints what the portal said. It also checks the counts the database keeps of installed software against a fresh count. It measures and does not yet hold anything to a limit |
| Every secret is given the same way, in a file: the database's address with `--database-file` and an agent's one-time enrolment token with `--enrol-file`, which also reads standard input, so that neither is on a command line or in the environment, where others on the machine can read it. The page that makes a token hands out the command that does this. Either given as it was before still works and draws a warning at each start that names the file way. What the programs write that is secret is for its owner alone, what they keep to check a secret is a hash, and none is logged; the README's table lists each | built; a unit test of the reader (file, standard input, both, neither, empty, an error that never repeats the secret) and `tests/portal.sh`: an agent enrolled with its token on standard input, a token in a file and one on the command line each read and tried, the warning given for the last and for the portal's own address in these tests' environment, and no token in anything written. Not done: refusing a secret on the command line outright, which would break every installation that gives one so |
| Mail: the portal sends mail through a mail server named on the Settings page (server, port, protection, the address it is from, the name to sign in with), with the password given in a file at the start, `--mail-password-file`. TLS from the first byte or STARTTLS, the server's certificate held to its name; nothing is sent in the clear, and a server that does not offer STARTTLS gets nothing; no protection only to the same machine. A test message from the Settings page says what the server answered. A report can be set up to mail its owner each time it is made: what was made, how many lines, and a link, never the report itself. A report whose mail cannot be sent is made and kept all the same and says why. It is step 8 of the database | built; unit tests against a mail server inside the test (each protection, a message whole with any characters, no header of a sender's choosing, every refusal, a report mailed and one whose server is gone), and `tests/mail.sh` end to end against three real mail servers in containers on a real database. Not done: mail to anybody but a report's owner, a report attached, mail about anything but a report |
| Packages from both angles. On a device: everything installed on it with the update that waits for each package beside it, a filter for those that have one, ticks, and one button that makes a job of the ticked; an update that is held back says why and has no tick; updates that are for no package in the list (a container's image, an update of the system itself, a package not yet installed) are counted and stay on the device's own page. Across the fleet: each package on the Software page says on how many devices an update waits that can be installed, links to them, and offers to update them all through the job form. An update is matched to an installed package by kind and name as each family's own programs give them (dnf's architecture after the name, apt's after a colon), exactly, and where names cannot be held to mean the same package nothing is matched: Windows programs and winget's names are not | built; unit tests of the matching for every kind, of both pages, of the job each makes and of who is offered what, and `tests/families.sh` on a real machine of each Linux family: every update the machine reports lands on a package it reports as installed. Not done: Windows programs and FreeBSD's base system are not matched to an installed package |
| A portal under a memory limit heeds it: started in a container that has one, or as a service with `MemoryMax=`, it reads the limit and tells Go, which collects what is no longer used before the limit is reached | built; the reading is unit tested for both kinds of control group, and measured with 2000 devices under a limit of 1000 MB: every page read and 879 MB held, where the same portal told not to heed it was ended by the kernel |
| Rules for cleaning up, on the Settings page. Two are off until set: end a device's access once it has been silent for a number of days, which keeps the device and what it last reported; remove a job that ran once a number of days after it finished, with its runs, never a recurring job, a policy or a job with a run still open. One is on from the start, at 30 days, and can be changed or switched off: remove a device altogether that many days after its access was ended, with what it last reported, its runs and the devices it looked after. A device ended before the portal kept the day counts from the first pass after the upgrade, so an upgrade removes nothing at once. A device's page says the day it will be removed, and the button that ends access says what follows. They act in the daily pass and when the portal starts, never at the moment they are saved, and the page says what the next pass would take. Everything taken is in the activity record. Beside what the portal already removed by itself: logs and the activity record, finished runs, unused enrolment tokens, expired sessions | done; unit tests that the pass takes exactly what the page said and nothing else, a test of a removal on a real database server (every table, the counts of installed software, a device that comes again under its ID), and `tests/settings.sh` end to end, with forty days made to pass by the tests' own hand |
| A lost administrator token replaced from the command line (`portal new-admin-token <file>`): only while the portal is stopped, the new token written to a file of its owner's alone, the old one and its sessions ended, accounts untouched, a line in the activity record | done; a unit test, and `tests/storage.sh` against a real database |
| A fleet does not arrive all at once: every wait an agent makes has a random part (the scan interval give or take a tenth, asking for work give or take a fifth, a retry between half and all of its length), an agent that is restarted puts its first scan off by up to a minute while a new enrolment scans at once, and an agent told by the portal when to come back does so then and not sooner. The portal reads and takes in eight reports at a time, lets two thousand more wait up to twenty seconds, and answers the rest 503 with a `Retry-After` of a random length, before a byte of them is read | done; unit tests of the waits with the random part fixed, and of the turns, the waiting and the refusal over the wire. Not proved: a real flood, which the scale test is to make; the numbers are fixed in the program and not settings |
| Pages that stay quick as devices are added: what the Devices, Patches and Vulnerabilities pages need is kept between requests and follows a change at once, and a long list is cut at 500 lines and says so | done; `tests/speed.sh` holds every page and API answer to a time limit with 200 devices, and turns a list beyond its first page. Not done: a time limit at more than 200 devices, where `tests/scale.sh` measures and holds nothing to a limit |
| A device's list of pending updates kept in the database alone, and not in the portal's memory: the portal holds the counts of a list (what the list of devices, the overview and the rules of tags ask) and a sum by which the same list is known again, so that a report that changes nothing writes nothing. The Patches page and its API are made from a row the database keeps for each update across the fleet, with how many devices wait for it, kept right by triggers as the counts of installed software are. A device's own page, a policy's page, the vulnerabilities, the spreadsheet of pending updates and a key that sees some devices read the lists they need, a hundred devices to a reading. What a policy would install is counted from the devices' counts when it chooses by kind, by what installing takes and by security fix; a policy that chooses by name, leaves names out or waits some days is counted by the database, where the lists are, with what installing each update takes written beside it for the purpose. The database's choosing is held equal to the program's own by a test on a real server. A pattern with a class of characters or an escape in it, or one that is not plain ASCII, is counted from every covered device's list instead | built; a test follows one device through a report, another change, the same list again, a changed list, a save that fails and a restart, and tests on a real PostgreSQL 18 follow the counts through every change and a backup through its restoring; the end-to-end tests run on PostgreSQL 14 and 18 |
| The Software page read from counts the database keeps: for each version of each package, how many devices have it, and for each package by name, how many versions and how many installs. Both are kept right by triggers in the database, so that nothing that writes a device's software can leave them behind: a report, a restore, a folder of files read in, a device whose access ends or is given back. The page reads a row for each name it shows, the first twenty versions of each with how many more there are, and the first six devices that have each through an index by name; it never reads the fleet's software whole. `portal test-database software` compares both counts with the lists they are made from | done; the store's own test on a real server after every kind of change to a device's list, and `tests/storage.sh` after a restore, a folder read in and an upgrade. Not done: measured at more than 2000 devices; the spreadsheet and the API's search still read a line for each install, a page at a time |
| Gateway on Windows: the agent hands its gateway to winget as winget's own `--proxy`, when an administrator has allowed it for the agent's account, and says in its log when not; Windows Update takes none from the agent on Windows 10 and later, which the agent also says | done; proved on Windows 11 with a throwaway gateway: winget's source refresh came through it, and one further connection of winget's went straight out, unidentified. Not proved: Windows Update downloads, older Windows |
| Gateway: the agent hands its gateway to the container engine | planned |
| Operator accounts with their own passwords, three roles (viewer, operator, admin) checked on every request, and an activity log that names who did what; the administrator token stays as the way in when no account can sign in | done |
| Roles an administrator makes, changes and deletes, each a level (no access, read, read and write) in each of seventeen areas; viewer, operator and admin built in and fixed; every page, form and endpoint asks for an area and a level; a page shows only what its reader may use; nobody gives more than they hold; the portal is never left without an account that can manage accounts and roles | done; `tests/roles.sh`, and in a real browser by `tools/browser-test.sh` |
| Pages do not show what a role may not do | done |
| Second factor at sign-in: a time-based code from any authenticator app, set up by each account for itself, turned off by an admin for someone who lost their phone | done |
| Per-job co-owners and single sign-on | planned |
| Groups of devices, and staged roll-out: a few first, the rest after they prove healthy | planned |
| Vulnerability view: the published vulnerabilities each pending update fixes, from the update's own publisher (dnf and zypper advisories with their rating, apt changelogs including a kernel's, Alpine's security database, FreeBSD's list of published problems, Windows Update), a page of them across devices with filters and a spreadsheet, a count on the overview, and in the API | done; `tests/vulnerabilities.sh`. Read for real on Rocky, openSUSE, Ubuntu and Alpine, where every result was also checked against apk's own ordering of versions. pkg's reading is proved from its real output and found nothing to report on the FreeBSD test machine; Windows Update's is written from the fields it filled in for installed updates, with none pending to prove it on |
| Pending pacman updates say which CVEs they fix and how severe, from Arch's security tracker | done; the version order checked against the real `vercmp` over 1696 pairs on an Arch machine. Proved with a throwaway record of older versions, nothing installed; a naturally pending update is not yet proved |
| What an update fixes on snap, flatpak, winget, opkg and inside containers, and on a FreeBSD base system; vulnerabilities with no published fix | planned |
| A profile picture is shown as soon as it is chosen, placed by dragging, the arrow keys and a zoom, and saved as what is inside the circle | done; `tools/browser-test.sh`, in a real browser |

## 1. Container images

### Finding and applying updates

| Feature | Status |
|---|---|
| Compare the registry's digest with the local one before pulling | done |
| Pull and recreate with identical settings | done |
| Carry anonymous volumes across a recreate | done |
| Keep the old container until the new one starts; restore it on failure | done |
| Remove the superseded image | done |
| Report-only mode, for the whole run or one container | done |
| Work from local images only, never contacting a registry | done |
| Negotiate the engine API version | done |
| Private registries using the Docker client's stored logins | done |
| Explain every container that cannot be updated (digest pin, local build, image ID) | done |
| Preflight: build each container's replacement without starting it and report any setting that would differ | done |
| Wait for the new container's health check, or a settle time when it has none, and restore the old one if it fails, exits or restart-loops | done |
| Update Compose services after the services they depend on, and restart a dependent marked `restart: true` | done |
| Recreate containers that share an updated container's network namespace or link to it (today the pair is detected and left alone) | planned |
| A `depends-on` label for containers not managed by Compose | planned |
| A readiness probe per container (HTTP or TCP), for images whose supervisor keeps the container up while the application inside is failing | planned |
| Restart one at a time instead of stopping a group together | planned |
| Hold a new image back until it has been published for a set time | planned |
| Follow version tags (move from 1.2.3 to 1.2.4) instead of one moving tag | planned |
| Refresh a digest pin by rewriting the compose file | planned |
| Rebuild images made on the host when their base image changes | planned |
| Rebuild from a Git repository when its branch or tag moves | planned |
| Update itself | planned |
| Start stopped containers on their new image | planned |
| Remove anonymous volumes on request | planned |
| Custom stop signal per container | planned |
| Stop when free disk space is below a limit | planned |
| Credential helpers and registry mirrors | planned |
| Custom registry certificates and minimum TLS version | planned |
| Docker engines reached over TCP with TLS, and several hosts from one instance | planned |
| Swarm services, Kubernetes workloads, Podman, containerd | undecided |

### Choosing what to update

| Feature | Status |
|---|---|
| Opt a container out, or run opt-in only | done |
| Limit a run to named containers | done |
| Scopes, so several instances share a host without overlap | done |
| Include stopped or restarting containers | done |
| Exclude by name list, and by arbitrary label | planned |
| Let a container's own labels override the instance's settings | planned |

### Scheduling and control

| Feature | Status |
|---|---|
| Six-field cron schedule, fixed interval, single run | done |
| Schedule that keeps to the wall clock across a suspend or snapshot | written, not yet tested against a real suspend |
| Run once at start, then follow the schedule | planned |
| HTTP API: trigger a run, list containers and pending updates, history, health | planned |
| Metrics endpoint | planned |
| Health check for the program's own container that detects a dead scheduler | done |
| Container image built from scratch: the binary and a certificate bundle, nothing else | done |

### Hooks

| Feature | Status |
|---|---|
| Commands run inside the container before and after a check and an update, with time limits | planned |
| A failing pre-update command cancels that update | planned |
| Commands run on the host | planned |
| Copy files out of the old container into the new one | planned |

### Reporting

| Feature | Status |
|---|---|
| One summary line per run with counts | done |
| Structured (JSON) log output and log levels | planned |
| Email | planned |
| Chat and push services (Slack, Discord, Teams, Telegram, Matrix, ntfy, Gotify, Pushover, Signal) | planned |
| Generic webhook, MQTT, run-a-script | planned |
| Message templates, one message per run or per container | planned |
| Link to the release notes of the new version | planned |

### Inside containers and images

| Update type | Status |
|---|---|
| Operating-system packages that are out of date inside a running container or its image | planned |
| Language dependencies built into an image (pip, npm, gem, Go modules, jars) | planned |
| Images built on the machine whose base image has moved on: say so, and rebuild | planned |
| The remedy for each container: a newer image, a rebuild, or a patch in place marked as lost on recreate | planned |

## 2. Operating system packages

| Update type | Status |
|---|---|
| Debian and Ubuntu (apt): scan, with kept-back packages, security marking and reboot-required detection | done |
| Debian and Ubuntu (apt): install chosen packages, never adding or removing others, keeping local configuration | done |
| Fedora, RHEL and relatives (dnf, versions 4 and 5): scan with security marking, refresh, install chosen packages | done |
| openSUSE and SUSE (zypper): scan with security marking, refresh, install chosen packages | done |
| Alpine (apk): scan, refresh, install chosen packages | done |
| Arch and relatives (pacman): scan against a private copy of the package lists, so the system is never left half-refreshed; whole-system upgrade only, because Arch supports nothing else | done |
| Snap: scan and install chosen snaps | done |
| Flatpak: scan and install chosen applications; an item that publishes no version is shown by its build | done |
| Restart-needed detection on every Linux family and FreeBSD, by one check that asks each system in its own way | done; proved by a real kernel update and restart on Debian's and Red Hat's families, SUSE, Arch, Alpine and FreeBSD |
| Security marking on zypper, from the packages each pending security patch covers | done |
| Security marking on pacman and apk, which keep no local record of which updates are security fixes | planned |
| Windows Update: scan with security marking, install chosen updates, restart-required detection | done |
| Windows applications through winget: scan and install | done |
| Windows applications through Scoop and Chocolatey | planned |
| Windows drivers and optional updates as their own kinds | planned |
| macOS system updates and Homebrew | planned |
| FreeBSD (pkg): scan, refresh, install chosen packages, restart-needed detection. From FreeBSD 15 the base system is packaged, so this covers the operating system too | done |
| FreeBSD before 15, where the base system is patched as a whole by freebsd-update: fetch, report the patch level it would move to, install, restart-needed detection | done |
| OpenWrt packages (opkg): scan, refresh and install, on the device or agentlessly | done; install proved by an agent inside an OpenWrt system image, scan and refresh proved agentlessly against a real device |
| OpenWrt packages on releases that have moved to apk | planned |

## 3. Firmware and drivers

| Update type | Status |
|---|---|
| Linux firmware through fwupd | planned |
| Vendor tools on Windows, such as Dell Command Update | planned |
| Router and appliance firmware: report only by default | planned |

## 4. Everything else a host carries

| Update type | Status |
|---|---|
| Security data feeds: antivirus signatures, intrusion-detection rules, blocklists | planned |
| Language toolchains and global tools (pip/uv, npm, cargo, go, gem, rustup) | planned |
| Editors and their plugins | planned |
| Git checkouts that should follow a branch or tag | planned |
| Commands of your own, before and after everything else | planned |

## 5. Rules that apply to every update type

Applying everything automatically is only safe with limits, so each target
gets a policy:

| Policy | Meaning | Status |
|---|---|---|
| apply | Install as soon as it is found | done for containers |
| report | Find and report, never install | done for containers |
| window | Install only inside a named time window | planned |
| hold | Never move past a pinned version | planned |

| Rule | Status |
|---|---|
| Never reboot a machine unless its policy says so; report that a reboot is needed | planned |
| Update machines in a stated order, one at a time, stopping at the first failure | planned |
| A dry run for every update type that prints what would change and why | done for containers |
| A limit on how many things one run may change | planned |
