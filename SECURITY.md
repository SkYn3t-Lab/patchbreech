# Security policy

patchbreech installs software as an administrator on every machine it looks
after, so a hole in it matters more than one in most programs.

## Reporting a hole

Please do not open an issue for it. Use **Report a vulnerability** on this
repository's [Security page](https://github.com/SkYn3t-Lab/patchbreech/security):
the report is private between you and the maintainers.

Say which version (`patchbreech version`), which part (portal, agent,
gateway or the container updater), what somebody could do with it, and the
steps that show it. Leave out real tokens, passwords and addresses.

## Which versions get fixes

The newest release. A fix is a new release, and its entry in
[CHANGELOG.md](CHANGELOG.md) says what was wrong and who found it, unless
you would rather not be named.

## What is checked at every push, and once a day

GitHub runs these at every push, on every pull request and once a day
([.github/workflows/tests.yml](.github/workflows/tests.yml)):

- `go vet` and the unit tests;
- the unit tests again with Go's race detector, which finds two parts of
  the program changing the same thing at once;
- staticcheck, which reads the code for mistakes, as built for Linux,
  Windows, FreeBSD and macOS;
- govulncheck, the Go team's check for known holes in what the program
  calls, as built for Linux and for Windows.

Among the unit tests are ones that hand the program what somebody who means
harm would: package names that read as options, and broken or odd output
from tools, sign-in services and agents. Go's fuzzer starts from the same
tests; a push runs their starting inputs, not the fuzzer itself. Others
connect to the portal and from the agent, the mail sender and the database
client, and fail if the post-quantum key exchange is no longer offered.

The end-to-end tests, which install real updates on real systems, are not
run by GitHub.

## What to expect of it

How the parts trust each other, where secrets are kept, and what an agent
refuses to do is in [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) and in
[docs/PORTAL.md](docs/PORTAL.md#secrets).
