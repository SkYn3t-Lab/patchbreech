# The facts the compliance checks for FreeBSD are decided from. It only
# reads. Each fact is one section: a line "@@pbc@@ <name> <exit status>",
# then whatever the command printed, the same form compliance_facts.sh
# uses, and where a section has the same name it holds the same thing.
# What a section means is decided in compliance_bsd_checks.go, never here.
PATH=$PATH:/usr/local/sbin:/usr/local/bin:/usr/sbin:/sbin
export PATH
s() { n=$1; shift; o=$("$@" 2>&1); printf '@@pbc@@ %s %s\n%s\n' "$n" "$?" "$o"; }

# One line for each path: its mode, its owner's id, its group and its name.
# A path that cannot be examined gets a line that names it between quotes
# and carries what stat said, which is how its absence is known.
st() {
  for p in "$@"; do
    if o=$(stat -L -f '%Mp%Lp %u %Sg %N' "$p" 2>&1); then echo "$o"; else echo "cannot examine '$p': $o"; fi
  done
}

s uname uname -s
s uid id -u

# The SSH server is asked for its own effective settings. Match blocks can
# change a setting for some connections, and the server does not print
# them, so the files it reads are searched for one.
sshd=$(command -v sshd 2>/dev/null)
if [ -n "$sshd" ]; then
  s sshd.settings "$sshd" -T
  # With no configuration file the server prints what this build does by
  # default, which is what its algorithm lists are compared with.
  s sshd.defaults "$sshd" -T -f /dev/null
  sshfiles() {
    for f in "$@"; do
      [ -r "$f" ] || continue
      echo "$f"
      for g in $(sed -n 's/^[[:space:]]*[Ii][Nn][Cc][Ll][Uu][Dd][Ee][[:space:]]\{1,\}//p' "$f" | tr -d '"'); do
        case $g in /*) ;; *) g=/etc/ssh/$g ;; esac
        for h in $g; do [ -r "$h" ] && echo "$h"; done
      done
    done
  }
  if [ -r /etc/ssh/sshd_config ]; then
    l=$(sshfiles /etc/ssh/sshd_config); l=$(sshfiles $l); l=$(sshfiles $l)
    s sshd.match grep -il '^[[:space:]]*match[[:space:]]' $l
  else
    s sshd.match cat /etc/ssh/sshd_config
  fi
  keys=$("$sshd" -T 2>/dev/null | sed -n 's/^hostkey //p')
  [ -n "$keys" ] && s stat.hostkeys st $keys
fi

# Accounts. No password hash leaves the machine: for each account its
# name, its user id and what kind of thing its password field holds.
s passwd cut -d: -f1-3 /etc/passwd
s master.accounts awk -F: '/^#/ { next } NF >= 10 {
  p = $2
  if (p == "") k = "empty"
  else if (substr(p, 1, 1) == "*") k = "locked"
  else if (substr(p, 1, 1) == "$") { split(p, a, "$"); k = "scheme-" a[2] }
  else k = "plain"
  print $1 ":" $3 ":" k }' /etc/master.passwd

# Permissions and ownership.
s stat.files st /etc/master.passwd /etc/spwd.db /etc/passwd /etc/pwd.db /etc/group \
  /etc/ssh/sshd_config /usr/local/etc/sudoers /etc/crontab /etc/cron.d /var/cron/tabs \
  /boot/loader.conf /boot/loader.conf.local /boot/device.hints /tmp /var/tmp
dirs=/etc
[ -d /usr/local/etc ] && dirs="$dirs /usr/local/etc"
s etc.worldwritable find $dirs -xdev -type f -perm -0002

# Kernel settings, each asked by name.
for k in kern.securelevel security.bsd.see_other_uids security.bsd.see_other_gids \
  security.bsd.unprivileged_read_msgbuf security.bsd.unprivileged_proc_debug kern.randompid \
  security.bsd.hardlink_check_uid security.bsd.hardlink_check_gid kern.elf64.aslr.enable \
  net.inet.ip.forwarding net.inet6.ip6.forwarding net.inet.ip.redirect net.inet6.ip6.redirect \
  net.inet.icmp.drop_redirect net.inet6.icmp6.rediraccept net.inet.ip.sourceroute \
  net.inet.ip.accept_sourceroute net.inet.tcp.syncookies net.inet.icmp.bmcastecho; do
  s "sysctl.$k" sysctl -n "$k"
done

# The packet filters. One that is not in the kernel is not asked for its
# rules, because asking can load it.
for m in pf ipfw ipfilter; do s "fw.module.$m" kldstat -q -m $m; done
if kldstat -q -m pf 2>/dev/null; then
  s fw.pf.info pfctl -s info
  s fw.pf.rules pfctl -s rules
fi
if kldstat -q -m ipfw 2>/dev/null; then
  s fw.ipfw.enable sysctl -n net.inet.ip.fw.enable
  s fw.ipfw.rules ipfw list
fi

# Sockets that listen, mounted filesystems, the kernel's view of its clock.
s listen.tcp netstat -an -p tcp
s listen.udp netstat -an -p udp
s mounts mount -p
s time.ntptime ntptime

# The nightly security run: what periodic's own configuration comes to,
# read the way periodic reads it, and whether cron is there to start it.
pc() { ( . /etc/defaults/periodic.conf || exit 2; source_periodic_confs; for v in "$@"; do eval "echo $v=\${$v-unset}"; done ); }
s periodic.conf pc daily_status_security_enable security_status_pkgaudit_enable security_status_pkgaudit_period
cf=/etc/crontab
for f in /etc/cron.d/* /var/cron/tabs/root; do [ -f "$f" ] && [ -r "$f" ] && cf="$cf $f"; done
s periodic.crontab grep -Eh '^[^#]*[[:space:]]periodic[[:space:]]+daily' $cf
s cron.running pgrep -x cron
s pkgaudit.script st /usr/local/etc/periodic/security/410.pkg-audit
age() { echo $(( ($(date +%s) - $(stat -f %m "$1")) / 86400 )); }
s pkgaudit.age age /var/db/pkg/vuln.xml

# The console in single-user mode, the log daemon's arguments, auditing.
s ttys.console grep -E '^console[[:space:]]' /etc/ttys
args() { ps -axww -o comm= -o args= | awk -v c="$1" '$1 == c { $1 = ""; print }'; }
s syslogd.args args syslogd
s auditd.running pgrep -x auditd
printf '@@pbc@@ end 0\n'
