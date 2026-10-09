# The facts the compliance checks are decided from. It only reads. Each
# fact is one section: a line "@@pbc@@ <name> <exit status>", then whatever
# the command printed. It is plain sh and runs under busybox as well. What
# a section means is decided in compliance_checks.go, never here.
PATH=$PATH:/usr/local/sbin:/usr/sbin:/sbin
export PATH
s() { n=$1; shift; o=$("$@" 2>&1); printf '@@pbc@@ %s %s\n%s\n' "$n" "$?" "$o"; }

s uname uname -s
s uid id -u
s osrelease cat /etc/os-release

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
  [ -n "$keys" ] && s stat.hostkeys stat -L -c '%a %u %G %n' $keys
fi

# Accounts. No password hash leaves the machine: only the names of
# accounts whose password field is empty.
s passwd cut -d: -f1-3 /etc/passwd
s shadow.empty awk -F: '$2 == "" { print $1 }' /etc/shadow
s logindefs grep -E '^[[:space:]]*(PASS_MAX_DAYS|PASS_MIN_DAYS|PASS_WARN_AGE)[[:space:]]' /etc/login.defs

# Permissions and ownership. A file that is not there prints an error line
# that names it, which is how its absence is known.
s stat.files stat -L -c '%a %u %G %n' /etc/passwd /etc/shadow /etc/group /etc/gshadow \
  /etc/login.defs /usr/etc/login.defs /etc/ssh/sshd_config /etc/sudoers /etc/crontab /etc/cron.d /etc/cron.hourly \
  /etc/cron.daily /etc/cron.weekly /etc/cron.monthly /etc/crontabs /tmp /var/tmp \
  /boot/grub/grub.cfg /boot/grub2/grub.cfg /boot/extlinux.conf /boot/extlinux/extlinux.conf \
  /boot/loader/loader.conf /boot/efi/EFI/*/grub.cfg /etc/pam.d
s etc.worldwritable find /etc -xdev -type f -perm -0002

# Kernel settings, read where the kernel shows them.
# A kernel without IPv6 has no net/ipv6 at all, which is how that is known.
for k in net/ipv6/conf/all/forwarding net/ipv4/ip_forward net/ipv4/tcp_syncookies net/ipv4/icmp_echo_ignore_broadcasts \
  kernel/randomize_va_space kernel/dmesg_restrict \
  kernel/kptr_restrict kernel/yama/ptrace_scope fs/suid_dumpable fs/protected_hardlinks \
  fs/protected_symlinks; do
  s "sys.$k" cat "/proc/sys/$k"
done
for f in /proc/sys/net/ipv4/conf/*/forwarding /proc/sys/net/ipv4/conf/*/send_redirects \
  /proc/sys/net/ipv4/conf/*/accept_redirects /proc/sys/net/ipv4/conf/*/accept_source_route \
  /proc/sys/net/ipv4/conf/*/rp_filter /proc/sys/net/ipv6/conf/*/accept_redirects \
  /proc/sys/net/ipv6/conf/*/disable_ipv6; do
  s "sys.${f#/proc/sys/}" cat "$f"
done

# Mounts as the first process sees them, and as this one does.
s mounts.init cat /proc/1/mounts
s mounts.self cat /proc/self/mounts

# Listening TCP sockets and bound UDP sockets, as the kernel lists them.
s listen.tcp awk '$4 == "0A" { print $2 }' /proc/net/tcp
s listen.tcp6 awk '$4 == "0A" { print $2 }' /proc/net/tcp6
s listen.udp awk 'NR > 1 { print $2 }' /proc/net/udp
s listen.udp6 awk 'NR > 1 { print $2 }' /proc/net/udp6

# The packet filter. Asking a filter that is not loaded would load it, so
# each is asked only when the kernel already has it.
nf=absent
if [ -d /sys/module/nf_tables ] || grep -q '/nf_tables\.ko' "/lib/modules/$(uname -r)/modules.builtin" 2>/dev/null; then nf=loaded; fi
s fw.nftables echo $nf
if [ $nf = loaded ]; then
  s fw.nft.ruleset nft list ruleset
  s fw.iptables.version iptables -V
  case $(iptables -V 2>/dev/null) in *nf_tables*) s fw.iptables.input iptables -S INPUT ;; esac
  case $(ip6tables -V 2>/dev/null) in *nf_tables*) s fw.ip6tables.input ip6tables -S INPUT ;; esac
fi
s fw.legacy.tables cat /proc/net/ip_tables_names
if grep -qx filter /proc/net/ip_tables_names 2>/dev/null; then
  if command -v iptables-legacy >/dev/null 2>&1; then
    s fw.legacy.input iptables-legacy -S INPUT
  else
    case $(iptables -V 2>/dev/null) in *legacy*) s fw.legacy.input iptables -S INPUT ;; esac
  fi
fi
# The same for IPv6, which has tables of its own.
s fw.legacy6.tables cat /proc/net/ip6_tables_names
if grep -qx filter /proc/net/ip6_tables_names 2>/dev/null; then
  if command -v ip6tables-legacy >/dev/null 2>&1; then
    s fw.legacy6.input ip6tables-legacy -S INPUT
  else
    case $(ip6tables -V 2>/dev/null) in *legacy*) s fw.legacy6.input ip6tables -S INPUT ;; esac
  fi
fi

# Time: whether the kernel says its clock is synchronized.
s time.timedatectl timedatectl show -p NTPSynchronized
s time.adjtimex busybox adjtimex
command -v chronyc >/dev/null 2>&1 && s time.chronyc chronyc -n tracking

# Automatic updates.
t() { s "timer.$1.enabled" systemctl is-enabled "$1"; s "timer.$1.active" systemctl is-active "$1"; }
if command -v apt-config >/dev/null 2>&1; then
  s upd.apt.periodic apt-config dump APT::Periodic
  s upd.apt.origins apt-config dump Unattended-Upgrade
  s upd.apt.package dpkg-query -W -f '${db:Status-Abbrev}' unattended-upgrades
  t apt-daily.timer
  t apt-daily-upgrade.timer
fi
if command -v dnf >/dev/null 2>&1 || command -v dnf5 >/dev/null 2>&1; then
  t dnf-automatic.timer
  t dnf-automatic-install.timer
  t dnf5-automatic.timer
  s upd.dnf.conf grep -E '^[[:space:]]*apply_updates[[:space:]]*=' /etc/dnf/automatic.conf
  s upd.dnf5.conf grep -E '^[[:space:]]*apply_updates[[:space:]]*=' /etc/dnf/dnf5-plugins/automatic.conf
fi
if command -v zypper >/dev/null 2>&1; then
  t transactional-update.timer
fi

# The audit daemon, as the kernel reports it.
s audit.status auditctl -s

# Mandatory access control.
s mac.lsm cat /sys/kernel/security/lsm
s mac.selinux cat /sys/fs/selinux/enforce
s mac.apparmor.enabled cat /sys/module/apparmor/parameters/enabled
s mac.apparmor.enforced grep -c '(enforce)' /sys/kernel/security/apparmor/profiles

# PAM stacks, without their comments.
for d in /etc/pam.d /usr/etc/pam.d /usr/lib/pam.d; do
  [ -d "$d" ] || continue
  for f in "$d"/*; do
    [ -f "$f" ] && s "pam.$f" grep -v -e '^[[:space:]]*#' -e '^[[:space:]]*$' "$f"
  done
done
printf '@@pbc@@ end 0\n'
