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

## What to expect of it

How the parts trust each other, where secrets are kept, and what an agent
refuses to do is in [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) and in
[docs/PORTAL.md](docs/PORTAL.md#secrets).
