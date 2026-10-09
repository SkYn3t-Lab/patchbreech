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
# The package is being removed, and not replaced by another.
if [ -d /run/systemd/system ] && [ ! -e /etc/systemd/system/patchbreech-agent.service ]; then
	systemctl disable --now patchbreech-agent.service || true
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
