# What the packages do when they are installed and removed. This file is
# not run as it is: tools/packages.sh puts each part into the .deb's
# maintainer scripts and the .rpm's scriptlets, so that both packages do
# the same thing. A part is everything between its "#part" line and the
# next.

#part installed
# The package was installed for the first time.
mkdir -p /etc/patchbreech
chmod 700 /etc/patchbreech
if [ ! -e /etc/patchbreech/agent.env ]; then
	cp /usr/share/patchbreech/agent.env /etc/patchbreech/agent.env
	chmod 600 /etc/patchbreech/agent.env
fi
if [ -e /etc/systemd/system/patchbreech-agent.service ]; then
	echo "patchbreech: this machine already has an agent that \"patchbreech install agent\" made, and it is left running as it is. To run the package's agent in its place: /usr/local/bin/patchbreech uninstall agent"
elif [ -d /run/systemd/system ]; then
	systemctl daemon-reload || true
	if grep -q '^PATCHBREECH_PORTAL=.' /etc/patchbreech/agent.env; then
		systemctl enable --now patchbreech-agent.service || true
	else
		echo "patchbreech: name the portal in /etc/patchbreech/agent.env and put a token from its Add a device page in /etc/patchbreech/token, then: systemctl enable --now patchbreech-agent"
	fi
fi

#part upgraded
# A newer package replaced an older one: an agent that is running is
# started again on the new program, and one that is not is left alone.
if [ -d /run/systemd/system ]; then
	systemctl daemon-reload || true
	systemctl try-restart patchbreech-agent.service || true
fi

#part removing
# The package is being removed, and not replaced by another. What its agent
# changed in the settings of container engines (--engine-gateway) goes too.
if [ ! -e /etc/systemd/system/patchbreech-agent.service ]; then
	[ ! -d /run/systemd/system ] || systemctl disable --now patchbreech-agent.service || true
	/usr/bin/patchbreech service-removed agent || true
fi

#part removed
if [ -d /run/systemd/system ]; then
	systemctl daemon-reload || true
fi

#part purged
# Debian's "purge": what the machine was told and the identity the portal
# gave it go too. An agent made by "patchbreech install agent" keeps its
# identity in the same place, so it is left when there is one.
if [ ! -e /etc/systemd/system/patchbreech-agent.service ]; then
	rm -rf /etc/patchbreech /var/lib/patchbreech
fi

#part personal-installed
# The window is for the account that installs: the one that used sudo or
# pkexec, else the one at the computer's screen.
who=${SUDO_UID:-${PKEXEC_UID:-}}
if [ -z "$who" ] || [ "$who" = 0 ]; then
	who=
	seat=$(loginctl show-seat seat0 -p ActiveSession --value 2>/dev/null || true)
	[ -z "$seat" ] || who=$(loginctl show-session "$seat" -p User --value 2>/dev/null || true)
fi
who=$(id -nu "${who:-0}" 2>/dev/null || echo root)
if [ ! -d /run/systemd/system ]; then
	echo "patchbreech: this machine's services are not kept by systemd. To start patchbreech Personal: patchbreech install home --user <your account>"
elif [ "$who" = root ]; then
	echo "patchbreech: say whose computer this is, and patchbreech Personal starts: sudo patchbreech install home --user <your account>"
else
	/usr/bin/patchbreech install home --user "$who" || echo "patchbreech: once that is mended: sudo patchbreech install home --user $who"
fi

#part personal-upgraded
if [ -d /run/systemd/system ]; then
	systemctl try-restart patchbreech-home.service || true
fi

#part personal-removing
/usr/bin/patchbreech uninstall home || true

#part personal-removed
if [ -d /run/systemd/system ]; then
	systemctl daemon-reload || true
fi

#part personal-purged
# What was chosen on the page and the history go too.
rm -rf /var/lib/patchbreech-home
