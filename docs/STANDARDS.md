# Security standards

This page compares patchbreech with the published security recommendations of OWASP
and NIST, point by point: how it meets each one, which test checks that, and what
is still missing.

A program reaches patchbreech in three ways: the API over HTTP, the tools for
an AI assistant (the Model Context Protocol), and the command line. Each
exists for a portal and for one computer by itself:

| | A portal | One computer ([HOME.md](HOME.md)) |
|---|---|---|
| Over HTTP | `/api/v2` ([API.md](API.md)) | the service's own routes, on 127.0.0.1 |
| Tools for an assistant | `patchbreech mcp` ([MCP.md](MCP.md)) | `patchbreech home mcp` |
| Command line | `patchbreech api` | `patchbreech home ...` |

A row that says "owed" is something patchbreech doesn't do yet.

## OWASP API Security Top 10 (2023)

| | The risk | The portal's API | The home service |
|---|---|---|---|
| API1 | A program reads or changes an object that is not its own | A key is made for all devices, for tagged ones or for chosen ones, and every request sees the portal only as that key may. A device outside it answers 404, as one that does not exist does. IDs are random. `tests/api.sh`, "a key for some devices only" | One computer, one key: there is no second owner |
| API2 | Signing in can be got around | A key is 24 random bytes, shown once and kept as a hash; it can have a last day, ends with its account, and is sent in a header, never in an address. Ten failed attempts in a minute from one address pause that address, and a hundred from everywhere pause all (a setting). A cookie of the pages is no key | The key is 32 random bytes in a file that only the account that installed patchbreech can read. A browser is let in by a code that works once, within a minute |
| API3 | A program reads or sets a field it should not | Every answer is a shape written out field by field, so nothing kept about a device reaches a program by accident; a request is read into a shape of its own in the same way. A unit test holds the shapes to the API's description | A request with a field the service does not know is refused |
| API4 | Requests without limit | A body is at most 1 MB, and 8 MB for the setup as a file; a list comes at most 5000 at a time, a key is answered 600 requests in a minute and then 429 with `Retry-After`, and reading a request or writing an answer may take 60 seconds | A body is at most 1 MB; the tools' server runs 4 calls at once and 120 in a minute |
| API5 | A program uses a function it has no right to | Every route names an area and a level and is refused to a key without them; a route registered without both stops the portal at its start. `tests/api.sh` asks every route with a key of each single permission. A key acts with its owner's role: tokens for adding devices and the end of a device's access need the permission to add and remove devices, which of the built-in roles the administrator alone has. Accounts, roles and sign-in providers go through the functions the pages' own forms go through, so a key gives no role that holds more than its account's, never changes its own account's rights and never leaves the portal without an administrator; a unit test holds every form of the pages to a request of the API or to a stated reason why a program has none. A key made for some devices is refused what concerns the whole fleet, which tags, those tokens, the settings, the accounts and the roles do | Reading is open to the computer's own accounts, and every change needs the key; one function decides for all routes |
| API6 | A flow that does harm when automated | Installing and restarting are jobs: they can wait for approval, wait some days after an update appears, and go to a few devices first. To an assistant they are marked destructive, as are deleting a tag, ending a device's access and withdrawing a token, and so is making a token for adding devices, which a tool writes to a file and never answers | Installing, uninstalling, rolling back, restarting and deleting are marked destructive for an assistant |
| API7 | The server is made to fetch an address | No request can name the address of a webhook: it names a file in a folder that only whoever runs the portal can write to, the call follows no redirect, and what came back is in no answer, only its status. One kind of request names an address the portal itself fetches: a sign-in provider's, an administrator's to say, with the permission to change settings. It is fetched over `https` (plain `http` only on the portal's own machine), follows no redirect, takes at most 1 MB in 15 seconds, and what came back is never in an answer; a private address is allowed, because an organization's provider may well be on one. Where a program comes from (`/api/v2/vendor-releases`) can name one that agents fetch, held to the publisher's checksum or signature it names; it is an administrator's to say, with the permission that runs scripts | An update source takes a publisher's page, which the service fetches: only over `https`, and never from this computer or a private network, whatever name or redirect leads there, and directly, never through a proxy named in the environment. A unit test asks for a page on the machine itself, by address and by name |
| API8 | A setting left open | Routes answer to their own method alone; no other site's page may read an answer (no cross-origin header is ever sent); answers carry `Cache-Control: no-store`; an error is one sentence and never a trace | The service listens on 127.0.0.1 alone and answers under its own names alone, so another site's page cannot reach it through a made-up name; a change comes from its own page or with the key, and says it is JSON |
| API9 | Routes nobody knows of | The description in OpenAPI 3.1 is held to the routes by a unit test, both ways, and so are the tools and the commands. `/api/v2` is the one version | The manual's list of routes is held to the service by a unit test, both ways |
| API10 | Trusting what another service answers | The tools and the commands follow no redirect, so a key goes only where it was sent, read at most 4 MB, and check the portal's certificate | The same for what a publisher's page answers |

Owed: the portal's and the agents' own fetches (the list of exploited
vulnerabilities, the EPSS scores, package indexes, release pages) are not in this table. An
administrator's definition of a program may name a page inside the network,
which is wanted there.

## OWASP ASVS 5.0, chapter 4: API and web service

The chapter's requirements that apply here. GraphQL and WebSocket are not
used, so 4.3 and 4.4 have nothing to be held to.

| | What it asks | How it is met |
|---|---|---|
| 4.1.1 | An answer with a body names its content type | Every answer of both APIs is `application/json`, an error as well, and JSON is UTF-8 by its own standard |
| 4.1.2 | An API does not quietly redirect plain HTTP to HTTPS | Neither does. A portal serves HTTPS itself (`--tls-cert`) or sits behind a proxy that does; the tools and the commands refuse a portal's address that is not `https`, other than on the machine itself |
| 4.1.3 | A header a proxy sets cannot be set by the client | Behind a proxy (`--behind-proxy`) the portal reads one such header, `X-Forwarded-For`, for the address it logs, and takes the last address in it, which the proxy wrote. What a client put in front is not believed. A unit test holds it |
| 4.1.4 | Only the methods a route supports are answered | A route is registered with its method and answers no other |
| 4.1.5 | A highly sensitive message is signed by itself | Not done for a request of the API, which is trusted by its key over TLS. What an agent installs as a new version of itself is: the list of programs is signed with two keys |
| 4.2 | Message boundaries are read one way | Both servers are Go's own HTTP server and nothing else reads a request before it |

## OWASP ASVS 5.0, chapter 1: encoding and sanitization

| | What it asks | How it is met |
|---|---|---|
| 1.1.1, 1.1.2 | Decoded once, and escaped last | A request is decoded once, by Go's own server, and a value is escaped where it is written into a page, by the template |
| 1.2.1, 1.2.3 | Escaping that fits the place | Every page is made by Go's `html/template`, which escapes for where a value stands: text, an attribute, an address, a script. Nothing in the program switches that off. JSON is written by Go's own encoder |
| 1.2.2 | Addresses are built with their parts encoded, and only safe kinds | A part of an address is escaped as it is put in, and the template refuses an address of a kind that runs script |
| 1.2.4 | No injection into the database | Every statement is sent with its values apart from its text |
| 1.2.5 | No injection into the operating system | A program is started with a list of arguments and no shell; where a shell is needed, as on a device reached over SSH, its script is fixed text of the program and a value goes in as an argument of its own, never into the text. A tool's values reach a command each in one word with its option's name and an equals sign, so none is read as an option, and a name that begins with a dash is refused. A saved script is run as written, which is what it is for: who may save one is a permission of its own |
| 1.2.6 to 1.2.8 | LDAP, XPath, LaTeX | None is used |
| 1.2.9 | A pattern cannot be bent | No regular expression is built from what somebody typed: a name with `*` is matched as a pattern of names and never compiled |
| 1.3.1, 1.3.4, 1.3.5 | HTML, SVG and markup from people are cleaned | None is taken. A picture has to be a PNG, JPEG or GIF and is drawn again by the portal as a PNG, so nothing of the file that came is kept |
| 1.3.2 | No code is made from text | Nothing evaluates text as code, and the Content-Security-Policy forbids the browser any script that is not a file of the portal's own |
| 1.3.6 | The server cannot be sent to fetch what it should not | The home version takes an update source from public addresses alone. The addresses the portal fetches are an administrator's to enter, and are not held to a list (13.2.4 below) |
| 1.3.7 | No template is built from input | The templates are part of the program |
| 1.3.10 | No format string from outside | Go's `vet` checks every one at each push |
| 1.3.11 | Nothing is injected into mail | What goes into a header is made one line first |
| 1.4.1 to 1.4.3 | Memory is handled safely | Go checks every bound and frees memory itself. Only the files that call the operating system's own functions step outside that, as those calls require |
| 1.5.1 | XML is read strictly | Go's reader fetches nothing a document points to, and a sign-in answer with a DOCTYPE is refused outright |
| 1.5.2 | What is read back cannot choose what it becomes | JSON is read into shapes the program names; nothing that came in names a type |

## OWASP ASVS 5.0, chapter 2: validation and business logic

For a portal's API.

| | What it asks | How it is met |
|---|---|---|
| 2.1.1 to 2.1.3 | What a value may be, and the limits, are written down | [API.md](API.md) and `openapi.json` name every field with its kind; the limits are in API.md: a body of 1 MB (8 MB for the setup as a file), 5000 items a page, 2000 devices named in one request, 600 requests a minute |
| 2.2.1, 2.2.2 | A value is checked against what is allowed, where the client cannot reach | Every change goes through the function the page's own form goes through, in the portal: a tag's name, a schedule, a kind of update and a device's ID are each held to what exists or to a pattern, and what does not fit is answered 400 with the reason |
| 2.2.3 | Values that belong together fit each other | A tag by a rule needs what the rule asks, and a rule without it is refused; a job run once needs its time, and each of its choices is one of the words API.md lists |
| 2.3.1 | A flow keeps its order | A run is approved only while it waits, canceled only before a device has started it, and a token adds no machine once it is used up or withdrawn; each is answered 409 or 400 otherwise |
| 2.3.2 | The limits are kept | The ones above, each by the portal |
| 2.3.3 | A change happens whole or not at all | One request is one commit to the database. When that fails, what the request changed in memory is undone and it is answered 503 |
| 2.3.4 | What is limited cannot be taken twice | A token's count of machines and a run's state change under the portal's one lock |
| 2.3.5 | What matters most takes two people | A setting names on how many devices a job needs a second person. Such a job runs only once somebody other than who made it, who asked for the run or who changed a script it uses has approved it, and a change to the job or to such a script asks again. It is off until set. The administrator token counts as a person of its own, so who holds it and an account can be both |
| 2.4.1 | Calling without end is stopped | 600 requests a minute for a key, then 429; ten keys that fit nothing in a minute pause the address they came from, and a hundred from everywhere pause all |

## OWASP ASVS 5.0, chapter 3: web frontend security

For a portal's pages in a browser. The home version's page answers its own
computer alone, at that computer's own address and so without TLS: the rows
about TLS have nothing there. Its cookie is `HttpOnly` and `SameSite=Strict`,
and its content policy allows less still.

| | What it asks | How it is met |
|---|---|---|
| 3.2.1 | An answer is not shown as something it is not | Every answer names its type and says `X-Content-Type-Options: nosniff`, and the content policy lets a page load only the portal's own files. What the API answers is JSON and is served as JSON |
| 3.2.2 | Text is put on a page as text | The pages are made by a template engine that escapes for where a value lands, and their few scripts set text and never HTML |
| 3.3.1, 3.3.3 | A cookie is for TLS and for this host alone | Over TLS every cookie of the portal's is `Secure` and its name begins with `__Host-`, so a browser takes it from this host alone and never from a neighboring name or a page without TLS, and the portal reads it under that name and no other. A portal that is reached without TLS, as on one's own machine, cannot have the prefix and uses the plain name. A unit test holds both |
| 3.3.2, 3.3.4 | A cookie goes only where it is meant to, and scripts cannot read it | `SameSite=Strict` and `HttpOnly` on each. The session is in the cookie alone, never in an address or a page |
| 3.4.1 | A browser is told to use TLS from then on | A portal reached over TLS, its own or a proxy's, sends `Strict-Transport-Security` for a year, for its own name and the names below it, on every answer. One reached without TLS does not, since a browser would ignore it |
| 3.4.2 | No other site reads the answers | No answer carries a header that allows it |
| 3.4.3, 3.4.6 | A content policy on every answer, and no framing | `default-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'`: a page loads the portal's own files and nothing else, runs no script written into a page, and is shown inside no other page |
| 3.4.4, 3.4.5 | No guessing of types, and nothing told to other sites | `X-Content-Type-Options: nosniff` and `Referrer-Policy: no-referrer` on every answer. A unit test holds the headers of this and the three rows above |
| 3.5.1, 3.5.2 | A change comes from the portal's own pages | Every form carries a token that is the session's own and is refused without it, and the cookie is not sent with a request another site begins. The portal does not rely on a browser's preflight |
| 3.5.3 | Nothing is changed by a request that only reads | Every page and request that changes something is a POST, PUT, PATCH or DELETE and is registered with the permission it needs; a unit test fails for one that is not |
| 3.5.4 | Each application has a host name of its own | The portal expects a name of its own, and [PORTAL.md](PORTAL.md) puts it behind a proxy under one. Its cookies and its content policy are for that name alone |
| 3.5.5 | Messages between windows are checked | The pages use none |
| 3.7.1 | Only technology that browsers still support | Plain HTML, CSS and a little script; no plug-in |
| 3.7.2 | A person is sent to another site only where that is meant | To a sign-in provider that an administrator entered, and nowhere else: an address a form names to go back to has to be a path of the portal's own |

## OWASP ASVS 5.0, chapter 5: file handling

| | What it asks | How it is met |
|---|---|---|
| 5.1.1, 5.2.1, 5.2.2 | What may be sent is written down, bounded and checked | The portal takes one kind of file from a person, a picture for an account: PNG, JPEG or GIF by its content, at most 2 MB, 16 to 6000 pixels a side, and drawn again by the portal |
| 5.2.3 | A packed file is bounded before it is unpacked | The portal unpacks nothing it is sent. An agent that takes a program from a release page stops at a size limit, for the download and for what it unpacks |
| 5.3.1, 5.3.2 | A file that came in is never run, and its name is not trusted | A picture is kept in the database under its account's name, which the program checks, and is sent back as an image to people who are signed in, with the browser told not to guess its type |
| 5.4.1, 5.4.2 | A download's name is the program's | A spreadsheet and a log are named by the portal from what they hold and the day |
| 5.4.3 | Files from outside are scanned for malware | Not done. An agent holds a release file to the checksum or the signature its definition names; scanning it is left to the machine's own protection |

## OWASP ASVS 5.0, chapter 6: authentication

For a portal's pages, where people sign in. A program signs in with a key and
an agent with its own secret, which chapter 4 and the API Top 10 cover. The
home version has no sign-in: its page answers the computer it runs on.

| | What it asks | How it is met |
|---|---|---|
| 6.1.1, 6.3.1 | How guessing is slowed is written down, and done as written | Failed sign-ins, keys and enrollments are counted for a minute by the address they come from and by the account they name. Ten from one address pause that address, ten against one account pause that account from anywhere, and a hundred from everywhere together pause all, so whoever guesses pauses themselves and the account they guess at, and nobody else; the number is a setting, and [PORTAL.md](PORTAL.md) names it. A password takes a deliberate while to check (PBKDF2), and is not checked at all during a pause. Behind a proxy the portal has to be started with `--behind-proxy`, or every person has the proxy's address. `TestOneAddressPausesItselfAlone`, `TestAnAccountGuessedAtIsPausedAlone`, `TestEverybodyTogetherPausesAll` |
| 6.1.2, 6.2.11 | Words that belong to the organization are not used in passwords | They count for nothing toward a new password's twelve characters: the words listed in a setting, the account's own name and address, and the name patchbreech. `TestCommonWordsCountForNothingInAPassword` |
| 6.1.3, 6.3.4 | Every way in is written down and held to the same strength | A person: a name or email address with a password and, where the account has one, a one-time code; a sign-in provider (OpenID Connect or SAML) that an administrator entered; or the administrator token, a random value in a file on the portal's machine, for when nothing else works. A program: a key. An agent: the secret it was given when it enrolled. A sign-in provider that is let make accounts: a token of its own, 32 random bytes shown once and kept as a hash, which opens `/scim/v2/` for that provider and nothing else, and whose failures count like any other. There is no other way in |
| 6.2.1, 6.2.5, 6.2.9 | A password is long enough, of any characters, and may be long | Twelve characters at least beside the words of 6.2.11, any characters, no rule about kinds of character, and no upper limit but the size of the form (64 KB) |
| 6.2.2, 6.2.3 | A person can change their password, with the current one | On the account page, which asks for the current password and the new one; every session of the account ends with the change |
| 6.2.4, 6.2.12 | A new password is not one of the common or breached ones | Not as asked: a new password is held to its length beside the words of the row above, and to no list of common ones |
| 6.2.6, 6.2.7 | Password fields hide what is typed and let a password manager fill them | Every one is `type="password"` and says whether it takes the current or a new password; nothing stops pasting |
| 6.2.8 | A password is checked exactly as typed | Nothing is cut off, trimmed or changed in case before it is checked or kept |
| 6.2.10 | No password ends by age | None does |
| 6.3.2 | No account that everybody knows | A new portal has no account at all. Its administrator token is made at random at the first start |
| 6.3.3 | More than one factor is needed | The setting "A second factor at the sign-in is" makes it a rule: an account without a one-time code (TOTP) that signs in with its password can open no page until it has set one up, and a sign-in provider brings its own factors. It is off until an administrator turns it on, and otherwise each person adds one for themselves. The administrator token has none: it is the way in when nothing else works |
| 6.4.1 | First passwords and codes are random and short-lived | No password is made by the portal: an administrator types an account's first one. A token for adding devices is 128 random bits and ends after the hours a setting names |
| 6.4.2 | No hints and no secret questions | There are none |
| 6.4.3 | A forgotten password is replaced without going around the second factor | There is no page for it: an administrator sets a new password, which ends the account's sessions and leaves its second factor on |
| 6.4.4 | A lost second factor is replaced only for who it belongs to | An administrator turns it off for the account, and the activity record says who did. How the administrator knows who is asking is the organization's own |
| 6.5.1, 6.5.3 | A one-time code works once, from a key made at random | The key is 160 random bits. The step of the last code that was accepted is kept, and that code and every earlier one are refused; a unit test holds it |
| 6.5.5 | A one-time code lasts 30 seconds | Not as asked: a code is taken in its own half minute and in the one before and after, as RFC 6238 recommends for clocks that differ, so for a minute and a half at most. It still works once |
| 6.5.2, 6.5.4, 6.6.1 to 6.6.3 | Codes kept for later, and codes sent by phone, mail or push | There are none |
| 6.8.1 | One provider cannot sign in as another's person | An account is tied to a provider by that provider's own ID and the person's identifier there, never by an email address |
| 6.8.2 | What a provider asserts is signed, and the signature checked | An ID token is held to the provider's published keys (RS256, ES256 or ES384, as the key is made for); a SAML answer has to be signed, itself or its response, by a key of the provider's metadata, and never by a key it brings along. An encrypted SAML assertion is held to the same after it is decrypted. Unit tests hold these |
| 6.8.3 | A SAML answer is used once | It is taken only as the answer to a request this portal made, from the browser that began it, and that request is forgotten as it is used |
| 6.8.4 | Strength asked of a provider is checked | The portal asks none of a provider, so there is none to check |

## OWASP ASVS 5.0, chapter 7: session management

For a portal's pages. A program's key and an agent's secret are no sessions.

| | What it asks | How it is met |
|---|---|---|
| 7.1.1, 7.3.2 | How long a session lasts is written down and enforced | Twelve hours, or thirty days for somebody who ticks "remember me"; both are settings. The administrator token is never remembered |
| 7.3.1 | A session ends after a time without use | A setting, "Sign out a browser nobody has used for", from 5 minutes up; it comes as never, beside the twelve hours after which every session ends, and is the organization's to choose. A page that renews itself is no use of it. The time without use begins anew when the portal restarts |
| 7.1.2 | How many sessions an account may have is written down | Any number; the account page says how many there are and ends the others |
| 7.1.3, 7.6.1 | Sessions and sign-in providers | A sign-in through a provider makes a session of the portal's own, which lasts as any other does. Signing out at the provider does not end it, and signing out of the portal does not sign out of the provider: there is no single logout |
| 7.2.1, 7.2.2, 7.2.3 | A session is a random value that the server checks | 256 random bits in a cookie that scripts cannot read, of which the portal keeps only a hash, so what it stores signs nobody in |
| 7.2.4 | A sign-in makes a new session | Each sign-in makes one and ends the one that browser had |
| 7.4.1 | A session that was ended is of no use | Signing out deletes it in the portal, and so does its time running out |
| 7.4.2 | An account turned off or deleted is signed out | At once, everywhere; a unit test holds it |
| 7.4.3 | After a change of password or factor, the other sessions can be ended | A change of password ends every session of the account. The account page ends the others at any time, after the password |
| 7.4.4 | Signing out is easy to find | It is in the menu of every page. For an OpenID Connect provider an administrator can have it end the person's session at the provider too (RP-Initiated Logout); SAML single logout is not offered |
| 7.4.5 | An administrator can end sessions of one person or of all | Both are on the Accounts page and in the API, for the accounts whose role holds no more than that of who asks. Turning an account off or setting its password ends its sessions as well |
| 7.5.1 | The password is asked again before what signs a person in is changed | Before one's password or email address is changed, before a second factor is set up or turned off, and before an account is connected to a sign-in provider. A wrong one counts as a failed sign-in |
| 7.5.2 | A person sees their sessions and ends them, after the password | The account page lists each with its browser, its address, the provider it came through, when it began, was last used and ends, and ends the ones that are ticked, or all but this one, after the password |
| 7.6.2 | A session begins only by something the person does | By the sign-in form or by a provider's button, each a step the person takes |

## OWASP ASVS 5.0, chapter 8: authorization

For a portal's API. A portal is one organization's own, so 8.4.1, on tenants,
has nothing to be held to. Chapter 9, on tokens that carry their own content,
has nothing either: an API key is random, says nothing by itself and is
looked up at the portal.

| | What it asks | How it is met |
|---|---|---|
| 8.1.1 | The rules of who may do what are written down | [API.md](API.md), "Permissions": every request with the area and the level it needs, and the same for each request in `openapi.json` |
| 8.2.1 | A function is open only to who was given it | Every request names an area and a level and is refused to a key without them; a key holds a level only in the areas named when it was made, and none in an area added later |
| 8.2.2 | A thing is open only to who was given that thing | A key made for tagged or chosen devices is answered with those devices, their jobs and their tags, and with 404 for any other, as if it were not there |
| 8.2.3 | A field is open only to who was given it | An answer is a shape written out field by field and a request is read into the fields it may set. No field of an answer depends on who asks: what a key may not read is a request of its own |
| 8.3.1 | The rules are enforced where the client cannot reach | In the portal alone. The tools and the commands decide nothing |
| 8.3.2 | A change of rights counts at once | A key and its owner's role are looked up at every request, so a revoked key, an account turned off and a changed role count from the next one (`tests/api.sh`, `tests/mcp.sh`) |
| 8.3.3 | Rights are those of who asks, never of what passes a request on | The tools' server and the commands hold only the key they were given and send it on. A key acts with its owner's role |
| 8.4.2 | An administrator's way in has several layers | Not done beyond the key, its permissions and TLS: nothing looks at where a request comes from or at the machine it comes from |

## OWASP ASVS 5.0, chapter 10: OAuth and OpenID Connect

A portal is a client of the sign-in providers an administrator entered, and
nothing more: it gives out no tokens and takes none for its API.

| | What it asks | How it is met |
|---|---|---|
| 10.1.1 | Tokens go only where they are needed | The portal takes the ID token from the provider's answer, reads who signed in, and keeps neither it nor any other token. Nothing of it reaches the browser. The one exception is a provider set to be signed out of: its ID token is kept in memory until the person signs out, and then passes through their browser to that provider as the hint of whose session ends |
| 10.1.2, 10.2.1 | An answer is taken only for a sign-in this browser began | The authorization code flow with a proof key (PKCE, S256), and a `state` and a `nonce` made at random for each sign-in and tied to a cookie of the browser that began it. An answer without them, or the same answer a second time, is refused; unit tests hold it |
| 10.2.2 | One provider's answer is not taken for another's | Each provider has an address of its own that its answer comes back to, and the ID token's issuer has to be that provider's |
| 10.5.1 | An ID token is not replayed | Its `nonce` has to be the one this sign-in sent |
| 10.5.2 | A person is known by what cannot be given to another | By the provider's `sub`, never by an email address (6.8.1). An account the provider itself made is found at its first sign-in by the identifier the provider gave it for that person (`externalId`): the `sub`, or Microsoft Entra's object ID, and from then on by the `sub` |
| 10.5.3 | A provider's description is its own | The issuer that the description names has to be the address it was fetched from, which is the one an administrator entered |
| 10.5.4 | An ID token is for this client | It names exactly one audience, the portal's client ID, and `azp`, where given, is the same |
| 10.5.5 | Back-channel logout | Not offered, so there is nothing to forge |
| 10.3, 10.4, 10.6, 10.7 | What a server that gives out tokens has to do | The portal is none: its API takes its own keys and no OAuth token, and it signs nobody in to other applications |

## OWASP ASVS 5.0, chapter 11: cryptography

| | What it asks | How it is met |
|---|---|---|
| 11.1.1, 11.1.2 | The keys and the algorithms in use are written down | [ARCHITECTURE.md](ARCHITECTURE.md), "Security", says what is used where, and [PORTAL.md](PORTAL.md), "Secrets", how long each key lives and how it is replaced |
| 11.2.1 | Implementations that are validated | Every operation is one of Go's own `crypto` packages, and the program holds no code of anybody else's. An account's password is stretched by Go's `crypto/pbkdf2` |
| 11.2.2 | An algorithm can be replaced | A new version of the program is signed twice, with ML-DSA-65 and with Ed25519, and both have to hold; a stored password carries its own number of rounds, so that number can be raised |
| 11.2.3, 11.5.1 | At least 128 bits, and random values from a generator made for it | Every secret is from `crypto/rand`: an API key is 192 bits, a session and a device's secret 256, a token for adding devices 128. The IDs of jobs, runs and scripts are shorter and are no secrets: each is answered only to who may see the thing |
| 11.3.1 to 11.3.3 | No weak cipher, mode or padding | The program encrypts nothing itself: what is encrypted is TLS's, by Go. It decrypts one thing, an encrypted SAML assertion, and takes only RSA-OAEP and AES-GCM for it, by Go; RSA 1.5 and AES-CBC are refused |
| 11.4.1, 11.4.3 | No hash that is broken | SHA-256 for everything that is kept or compared, and SHA-512 where a publisher's sum is one. SHA-1 appears twice, in neither place to protect anything: in the one-time codes of a second factor, which authenticator apps compute with it (RFC 6238), and as the name a published Java library is looked up by |
| 11.4.2, 11.4.4 | A password is kept by a function made to be slow | PBKDF2 with HMAC-SHA256, 600,000 rounds and a salt of 16 random bytes for each account. A key, a token and a device's secret are random and long, and are kept as their SHA-256 |
| 11.6.1 | Signatures by approved algorithms | ML-DSA-65 (FIPS 204) and Ed25519 for the program's own releases; what a publisher or a sign-in service signs is checked with the algorithm it uses, and a sign-in service that signs with SHA-1 is refused |

## OWASP ASVS 5.0, chapter 12: secure communication

| | What it asks | How it is met |
|---|---|---|
| 12.1.1 | Only TLS 1.2 and 1.3, the newer one first | A portal that serves HTTPS itself (`--tls-cert`) takes TLS 1.2 and 1.3 and nothing older, which is Go's own default, and every connection this program opens asks for 1.2 at least. Both sides choose 1.3 when both have it |
| 12.1.2 | Only cipher suites that are recommended | Go's own list, which this program does not widen; for TLS 1.3 nothing can be chosen. The post-quantum key exchange X25519MLKEM768 is offered on every connection and used when the other side has it ([ARCHITECTURE.md](ARCHITECTURE.md)) |
| 12.1.3 | A client's certificate is checked before it is believed | Not used: a program is known by its key and an agent by its own secret |
| 12.1.4, 12.1.5 | Revocation is checked, and the name asked for is hidden | Not done: no OCSP stapling and no Encrypted Client Hello |
| 12.2.1 | TLS between a client and what faces outside, with no falling back | A portal serves HTTPS itself or stands behind a proxy that does; which of the two is the operator's. The tools and the commands follow no redirect, so a key is never sent on to another address |
| 12.2.2 | What faces outside has a certificate the public trusts | The certificate is the operator's. An agent, a tool and a command check it against the system's authorities, or against the one given with `--ca` |
| 12.3.1 to 12.3.4 | Every connection in and out is encrypted and checks the other side | To the database: `sslmode=verify-full` unless the address says otherwise, which is the operator's to decide for a database on the same machine. Mail is sent over TLS or STARTTLS, and never in the clear to another machine. An agent reaches its portal over TLS with the certificate checked |
| 12.3.5 | The parts of the system prove who they are to each other | An agent signs in with a secret of its own, made when it joined and kept as a hash at the portal; the portal signs in to the database with its password, bound to the server's certificate under TLS |

## OWASP ASVS 5.0, chapter 13: configuration

| | What it asks | How it is met |
|---|---|---|
| 13.1.1 | What the application connects to is written down | The portal connects to its database, to the mail server and the sign-in providers an administrator entered, and once a day to the list of exploited vulnerabilities (`--exploited-list`, CISA's unless another address or `none` is given) and to the EPSS scores (`--epss-scores`, in the same way), and once a day to Debian's and Ubuntu's security data (`--debian-security-data`, `--ubuntu-security-data`, in the same way). Who runs it can name two more: a log server (`--log-server`) and the addresses of webhooks (`--webhook-secrets`). It never connects to a device: agents come to it. An agent connects to its portal, to what the machine's own package managers and container registries are set to, and to the release pages an administrator named. A gateway connects to public addresses and to the private ones it was started with ([ARCHITECTURE.md](ARCHITECTURE.md)) |
| 13.2.1 | The parts sign in to each other, each as itself | An agent with a secret of its own, a program with its key, the portal to the database with the password in its address, to the mail server with its mailbox's |
| 13.2.2 | With the least rights that do | The portal needs one database and no right outside it, and the compose file that comes with it (`tools/docker/compose.yaml`) runs it as a user that is not root, with no capabilities and nothing to write but its data folder. An agent is the exception by its purpose: it installs software, so it runs as root or the system account, and does scripts and restarts only when started with `--allow-scripts` and `--allow-reboot` |
| 13.2.3 | No credential anybody could guess | There is none to begin with: the administrator token is made at random at the first start and written to a file for its owner alone, and a database or mail password is the operator's own |
| 13.2.4, 13.2.5 | A list of what may be connected to | The portal has no such list of its own: every address it connects to is one an administrator entered or whoever runs it named, as the row above says. A gateway has one: public addresses, and of private ones only those it was started with. The home version takes an update source from public addresses alone. Fencing the portal's own connections in is left to the network it runs in |
| 13.3.1, 13.3.2 | Secrets are kept by something made for it, and read by few | Every secret is given as a file (`--database-file`, `--mail-password-file`, `--sso-secrets`, `--webhook-secrets`, `--api-key-file`), which is what a container's or an orchestrator's secrets are, and one typed into a command is refused. What the portal makes itself (keys, sessions, agents' secrets, tokens for adding devices) it keeps as hashes. It has no vault of its own |
| 13.4.1 | No source-control folders where they can be reached | The image holds the program, its certificates and the programs it hands out, and nothing else: it is built from nothing, with no shell and no source |
| 13.4.2 | No debugging in production | The profiler is off unless `PATCHBREECH_PROFILE` names an address, which has to be one only the machine itself can reach, and it listens there and never on the portal's own address |
| 13.4.3 | No listing of folders | The pages' own files are answered by name, and the address of their folder with 404; a unit test holds it |
| 13.4.4 | No TRACE | Nothing answers it: every route names its method, and a unit test asks |
| 13.4.5 | Documentation and monitoring are not open by accident | The API's description (`/api/v2/openapi.json`) needs a key, and so do the numbers for a monitoring system (`/api/v2/metrics`). The portal's `/health` says to anybody whether it is well, and nothing else. A gateway's `/status` answers its counts to whoever can reach it, by intent |

## OWASP ASVS 5.0, chapter 14: data protection

| | What it asks | How it is met |
|---|---|---|
| 14.1.1, 14.1.2 | What is sensitive is named, with how it is kept | Passwords, keys, sessions, agents' secrets and tokens for adding devices: kept as hashes, each shown once when it is made. Saved scripts and the hardware and software of devices: kept as they are in the database, and in a backup, which is written for its owner alone ([BACKUP.md](BACKUP.md)). Logs: kept for the days the Settings page says, with what looks like a password, a key or a token struck out before a line is written. A formal list of protection levels beyond this is not kept |
| 14.2.1 | Nothing secret in an address | A key and a session travel in headers, and a token for adding devices in a request's body or on standard input. What an address may carry is a code that is good once and for a short time: the provider's at a sign-in, which is the protocol's, and the home version's that lets its own window in. The access log keeps a request's path and never what follows the question mark |
| 14.2.2, 14.3.2 | Nothing sensitive is kept in a cache | Every answer of the portal is sent with `Cache-Control: no-store`: pages, spreadsheets, logs, the API. The two exceptions say so themselves: the pages' own files, which hold nothing of the fleet, and a person's picture, for that browser alone. A unit test holds it |
| 14.2.3 | Nothing goes to a third party | The pages load nothing from anywhere else, which the Content-Security-Policy also forbids the browser |
| 14.2.4 | The rules for sensitive data are carried out | As in the first row; encryption of the database itself is the database's and the disk's, not this program's |
| 14.3.1 | Nothing stays in the browser after a session | The portal's pages keep nothing in the browser but the session's cookie, which signing out ends at the portal as well, and no page is cached |
| 14.3.3 | Nothing sensitive in the browser's storage | None is used by the portal's pages. The home version's page keeps one word there, which tab was open |

## OWASP ASVS 5.0, chapter 15: secure coding and architecture

| | What it asks | How it is met |
|---|---|---|
| 15.1.1, 15.2.1 | A time within which a vulnerable component is replaced, and nothing past it | The one component is Go itself. A release is refused unless it is built with the newest Go and `govulncheck` finds no known vulnerability the program reaches, and the same check runs at every push. A time in days is not written down |
| 15.1.2 | A list of every third-party library | There is none to list: `go.mod` names no library, so the program is its own source and Go's standard library. The home version's page carries two typefaces under the SIL Open Font License. A bill of materials as a file is not published with a release |
| 15.1.3, 15.2.2 | What is costly is known and fenced in | A key has a share of 600 requests a minute, a request's body is at most 1 MB, a list comes in pages, a spreadsheet is written under a deadline, failed sign-ins pause, and devices' reports are taken a few at a time with the rest told to come back ([ARCHITECTURE.md](ARCHITECTURE.md) has what a fleet costs, measured) |
| 15.2.3 | Nothing but what the program needs is in production | The image holds the program and the programs it hands out. Tests are files Go leaves out of a build, and the demo's fleet is made by a script that is not in the image |
| 15.3.1 | Only the fields that are meant | Every answer of the API is a shape of its own, held to [openapi.json](openapi.json) by a test, and what belongs to a permission a key lacks is left out of it |
| 15.3.2 | A redirect is followed only where that is meant | The fetch of the EPSS scores takes one step, from the address of the current scores to the day's file on the same server. The commands, the tools, the sign-in providers' fetches and the fetch of the list of exploited vulnerabilities follow none; the last says where it was pointed, and a unit test holds it. An agent's download of a release file goes where its publisher's page sends it, which is how such files are served, and is held to the checksum or signature the definition names |
| 15.3.3 | No field is set that was not meant to be | A request is read into a shape that has only what may be given: an `id`, who made a thing and when are the portal's to say, and one sent along is not taken |
| 15.3.4 | The address a request came from is the real one | Behind a proxy (`--behind-proxy`) it is the last entry of `X-Forwarded-For`, which the proxy itself wrote; without one, the connection's own |
| 15.3.5 | Values are of the type they are taken for | Go checks it when the program is built |
| 15.3.6 | The pages' scripts cannot be made to change objects they did not mean to | The portal's pages run two small scripts that build no object from a name anybody chose; the home version's page keeps names in a Map or a Set |
| 15.3.7 | A value given twice does not confuse | A form's value is read from the request's body alone, never from the address, and the first one counts |

## OWASP ASVS 5.0, chapter 16: logging and errors

For a portal's API. Every requirement of the chapter is level 2 or 3.

| | What it asks | How it is met |
|---|---|---|
| 16.1.1 | What is logged is written down | [API.md](API.md), "What is logged"; the Logs page, in [PORTAL.md](PORTAL.md); and [UPDATES.md](UPDATES.md), "When something goes wrong: the logs" |
| 16.2.1 | A line says when, where, who and what | The time, the method and the path, the status, the address it came from, the request's own ID, and the key's name with its owner |
| 16.2.2 | Times carry their zone | Every line begins with the time and its offset from UTC (RFC 3339). Keeping the machine's clock right is the machine's |
| 16.2.3, 16.2.4 | Logs go only where it is said, in a form a tool can read | One file a day in the log folder, standard output for whatever runs the program, and the log server named at the start, if one is; `key=value` pairs, a value in quotes when it needs them |
| 16.2.5 | Nothing secret is logged | A key is never written, only its name; the path of a request is logged without what follows the question mark; what looks like a password, a token or a key in any line is replaced by `[hidden]` |
| 16.3.1 | Every sign-in is logged, good or bad | A request is a line with its key's name; one with no key that fits is a line at `warn` with status 401, and ten of them in a minute pause the address they came from |
| 16.3.2 | A refusal is logged | At `warn`, with the reason |
| 16.3.3, 16.3.4 | What tries to get around a rule, and what goes wrong unexpectedly | Every request is a line with its status, whatever it was answered. A fault of the program is a line at `error` with the request's ID and where it happened, and so is a request answered 500 or more |
| 16.4.1 | Nothing sent from outside can forge a line | A value that holds a space, a quote, an equals sign or any character that is not printable is written in quotes with that character escaped, a carriage return too; a line of a device's own log is made one line before it is kept (a unit test of `internal/logs`) |
| 16.4.2 | Logs cannot be read or changed by who should not | The files are the program's account's alone (mode 600), and the Logs page needs its own permission. Nothing proves that a line was not changed afterward by somebody with the machine |
| 16.4.3 | Logs go to a separate system | `--log-server` sends every line on as it is made, as syslog over TLS, and is set where the program is started, not on a page. Every line is on standard output too, which a service manager or a container engine can send on |
| 16.5.1 | An unexpected error tells the client nothing of the inside | The answer names the request's ID and says the fault is in the log; no stack, no path, no statement of SQL |
| 16.5.2, 16.5.3 | It stays safe when something it needs is away or fails | With the database away a request that would change something is answered 503, reading goes on, and agents send again; a route registered without a permission stops the portal at its start, before it listens |

## The Model Context Protocol's security practices

From the protocol's own pages ("Security Best Practices", and "Tools" of
revision 2026-07-28).

| What they ask | How it is met |
|---|---|
| A local server uses standard input and output, so that only the assistant's program reaches it | `patchbreech mcp` and `patchbreech home mcp` speak on standard input and output alone. Neither listens on a port |
| A server over HTTP checks where a request comes from, and who sends it | The portal's `/mcp` refuses a request whose `Origin` is another site's, and one without an API key of the portal's. It gives out no session, so there is none to take over |
| A person is able to deny a tool call | Every tool says whether it changes something, in its description and in its annotations, and those that install, remove, restart or delete are marked destructive. Asking the person is the assistant's program's part: keep that question on |
| A token is never passed through | The portal's server holds one API key, read from a file, and sends it to the portal alone; at the portal's own address the key that came with a request is used for that request and kept nowhere. The home server reads the computer's own key and sends it to 127.0.0.1 alone |
| Input is held to its schema | An argument a tool does not take, or of another kind, is refused before anything is asked. On the home server a value goes to its command together with its option, and a name that begins with a dash is refused, so nothing an assistant sends is read as an option |
| What a tool returns is not trusted as instructions | The assistant is told that names and texts in an answer were reported by machines, programs and people, and are data |

## NIST SP 800-40r4, the guide to enterprise patch management

| Section | What it asks | Where patchbreech stands |
|---|---|---|
| 3.2 | An inventory of software and assets, kept current | Every device reports its system, hardware and installed software at each scan; containers and what is inside them as well. `list-devices`, `device-software`, `list-containers` |
| 3.3 | Plans for routine patching, emergency patching, emergency mitigation and assets that cannot be patched | Policies on a schedule; a job at once for an emergency, with vulnerabilities attackers already use marked from CISA's list; software past its end of support and software no source updates are listed (`list-not-covered`). Mitigations other than a patch are outside what patchbreech does |
| 3.4 | Each asset in a maintenance group | Tags, by hand or by a rule, and a policy for a tag. A tag says how important its devices are and can give their security fixes deadlines of their own |
| 3.5.1 | Phased deployment, a few assets first | A job or policy goes to tags in an order, or to a canary first |
| 3.5.5 | Exceptions tracked and reviewed regularly | The Held page names what nothing installs, each entry with who made it, why, and the day to look at it again; from that day on the Dashboard asks for it. A fix that is held counts as late like any other, and the Patching times page says how many of the late ones are held |
| 3.6 | The share patched by a plan's deadline, and the mean and median time to patch, by the importance of the asset and of the vulnerability | The Patching times page is the text's own table: a row for each urgency, a column for each importance, and in each cell the share installed by the deadline, the mean and the median time. The same in the API, as a tool, as a command and as a spreadsheet. The time runs from the first report that named an update to the first that no longer did, so it is as exact as the devices' scans are frequent |

## NIST SP 800-218, the Secure Software Development Framework 1.1

How patchbreech itself is made, practice by practice. Its source is
public, and it has one maintainer, and the rows say so where that is the answer.

| | What it asks | How it is met |
|---|---|---|
| PO.1 | The security requirements for the software and its making are written down | This page, for what the program is held to; [SECURITY.md](../SECURITY.md) for how a hole is reported and what is checked at every push |
| PO.2 | Roles and responsibilities | One maintainer decides, reviews and releases. Owed: nobody else reviews a change before it is released |
| PO.3, PO.4 | Tools that do the checking, and what a check has to say before software goes out | One named version of Go, the newest, in `go.mod`, the `Dockerfile` and the workflow, held to each other by a unit test. At every push and once a day GitHub runs `go vet`, the unit tests, the unit tests again with the race detector, `staticcheck` for four systems and `govulncheck`. A release is made only from a commit on which all of them pass and whose programs come out byte for byte as its signed list says |
| PO.5 | The machines software is made on are kept safe | Not described here: the project is made on its maintainer's own machines. What does not depend on them: a release's programs can be built again by anybody and compared, and agents take a new version only from a list signed with two keys, which are kept in a vault and read only for the signing |
| PS.1 | Code is kept from being changed by who should not | The repository is public to read. Its main branch can be neither deleted nor rewritten, and GitHub refuses a push that holds a secret it knows |
| PS.2 | Whoever gets a release can check it is the real one | Every release has the SHA-256 of each file, and the list of its programs is signed twice, with ML-DSA-65 and with Ed25519; [INSTALL.md](INSTALL.md) says how to check both. The programs are built so that anybody's build of the same version is the same bytes. Owed: the Windows program carries no publisher's signature that Windows itself checks |
| PS.3 | Every release is kept, with what went into it | Each version is a tag and a release on GitHub with its files and its notes, and none is removed. What goes into a program is the Go standard library and nothing else: `go.mod` names no module. Owed: that list as a file (SBOM) with each release |
| PW.1, PW.2 | The design answers the risks, and the design is reviewed | [ARCHITECTURE.md](ARCHITECTURE.md), "Security", says what is trusted with what: an agent comes to the portal and never the other way, secrets are kept as hashes, a script or a restart happens only on a machine whose agent was started to allow it. Owed: a written list of threats, and a review by somebody who did not write it |
| PW.4 | What is reused is sound and looked after | Nothing is reused but Go's standard library, kept at the newest release, and `govulncheck` says when a known hole in it is one this program reaches |
| PW.5 | Code is written to rules that keep holes out | The chapters of OWASP's ASVS above are those rules, each row checked in the code. Pages are made by a template engine that escapes for where a value lands, no command line is built from what somebody typed, and what the tools and the commands send is checked by the portal as a form's values are |
| PW.6 | The build is set up for safer programs | Go is memory-safe. The programs are built without C code (`CGO_ENABLED=0`), with `-trimpath` and no stamp of the tree they came from, so that one version is one set of bytes |
| PW.7 | Code is read or analyzed for holes | By `go vet` and `staticcheck` at every push. Owed: a second person's reading |
| PW.8 | The built program is tested for holes | Unit tests hand it what somebody who means harm would (names that read as options, broken output of tools, forged sign-in answers), with fuzz targets whose starting inputs run at every push; the race detector; and before a release the end-to-end tests of what it touches, on real systems, with real updates |
| PW.9 | The settings it comes with are the safe ones | An agent runs no script and restarts nothing unless it was started to; every secret is given in a file and one typed into a command is refused; a new portal has no account and a random administrator token; a key holds nothing it was not given; a tool that installs, removes or restarts is marked so for the assistant |
| RV.1 | Holes are looked for all the time, and reports are taken | Private reports through GitHub's "Report a vulnerability". `govulncheck` runs at every push and once a day, so a hole published in Go is seen without a change to the code |
| RV.2 | A hole is weighed and mended | A fix is a new release, and its entry in the changelog says what was wrong. The newest release is the one that gets fixes |
| RV.3 | The cause is found, and its like looked for | A fix comes with the test that would have caught it, and with a look for the same mistake elsewhere: the walk of each chapter above began that way. Owed: a written record of causes over time |

## How the code itself is kept

`SECURITY.md` at the top of the repository says how a vulnerability is
reported and what runs at every push and once a day: the unit tests with the race detector,
`staticcheck` and `govulncheck`. A release is built with the newest Go, its
programs come out the same byte for byte in anybody's build, and agents take
a new version of themselves only from a list signed with two keys.
