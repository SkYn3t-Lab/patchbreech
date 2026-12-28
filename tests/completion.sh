#!/bin/sh
# End-to-end test of the Tab key.
#
#   sh tests/completion.sh /path/to/patchbreech
#
# Starts each shell this machine has of bash, zsh and fish in a terminal, set up
# as "patchbreech completion --help" says and with a home folder of its own,
# types the beginning of a command, presses Tab and then Enter, and looks at
# which command the shell ran. What it runs is a stand-in that writes its
# arguments down, so nothing of patchbreech is started but the answers to Tab.
#
# Needs python3 and at least one of the shells. Says which were not there, and
# ends with status 3 when none was. PowerShell: tests/completion.ps1.
set -u
PB=${1:?usage: completion.sh /path/to/patchbreech}
command -v python3 >/dev/null || { echo "CANNOT RUN: needs python3"; exit 3; }
exec python3 -I - "$PB" <<'EOF'
import os, pty, select, shutil, subprocess, sys, tempfile, time

program = os.path.abspath(sys.argv[1])
fails = ran = 0

SETUP = {
    "bash": (".bashrc", "source <(patchbreech completion bash)\n", ["bash", "-i"]),
    "zsh": (".zshrc", "autoload -Uz compinit && compinit -u\nsource <(patchbreech completion zsh)\n", ["zsh", "-i"]),
    "fish": (".config/fish/config.fish", "set -g fish_greeting\n", ["fish", "-i"]),
}
# What is typed before Tab, and the command that has to come of it.
TYPED = [
    ("a command", "patchbreech home rollb", ["home", "rollback"]),
    ("a part of the program", "patchbreech gatew", ["gateway"]),
    ("an option", "patchbreech home schedule --mod", ["home", "schedule", "--mode"]),
    ("an option's value", "patchbreech home schedule --mode pl", ["home", "schedule", "--mode", "plan"]),
    ("a request of the portal", "patchbreech api list-enr", ["api", "list-enrollment-tokens"]),
    ("a file, where the program knows nothing", "patchbreech api get-device --ca a-certif", ["api", "get-device", "--ca", "a-certificate.pem"]),
]


def quiet(fd, still, most):
    """Read what the terminal shows until it is still."""
    seen, end = b"", time.time() + most
    while time.time() < end:
        if not select.select([fd], [], [], still)[0]:
            if seen:
                break
            continue
        try:
            seen += os.read(fd, 65536)
        except OSError:
            break
    return seen


for shell, (rc, words, start) in SETUP.items():
    if not shutil.which(shell):
        print("  -     %s is not on this machine" % shell)
        continue
    ran += 1
    home = tempfile.mkdtemp()
    os.makedirs(home + "/bin")
    os.makedirs(os.path.dirname(home + "/" + rc), exist_ok=True)
    with open(home + "/bin/patchbreech", "w") as f:
        f.write('#!/bin/sh\nif [ "${1:-}" = completion ]; then exec "%s" "$@"; fi\nprintf \'%%s\\n\' "$@" > "$HOME/ran.new"; mv "$HOME/ran.new" "$HOME/ran"\n' % program)
    os.chmod(home + "/bin/patchbreech", 0o755)
    open(home + "/a-certificate.pem", "w").close()
    open(home + "/" + rc, "w").write(words)
    env = {"HOME": home, "ZDOTDIR": home, "PATH": home + "/bin:/usr/local/bin:/usr/bin:/bin", "TERM": "xterm", "LANG": "C.UTF-8", "PS1": "> "}
    if shell == "fish":
        # As the help says: the script kept in fish's folder of completions.
        os.makedirs(home + "/.config/fish/completions")
        with open(home + "/.config/fish/completions/patchbreech.fish", "w") as f:
            subprocess.run([program, "completion", "fish"], stdout=f, check=True)
    pid, fd = pty.fork()
    if pid == 0:
        os.chdir(home)
        os.execvpe(shutil.which(shell), start, env)
    quiet(fd, 1.0, 15)
    for what, typed, want in TYPED:
        if os.path.exists(home + "/ran"):
            os.remove(home + "/ran")
        os.write(fd, typed.encode())
        quiet(fd, 0.4, 3)
        os.write(fd, b"\t")
        shown = quiet(fd, 0.8, 8)
        os.write(fd, b"\r")
        end = time.time() + 8
        while not os.path.exists(home + "/ran") and time.time() < end:
            time.sleep(0.1)
        got = open(home + "/ran").read().splitlines() if os.path.exists(home + "/ran") else None
        quiet(fd, 0.4, 3)
        if got == want:
            print("  ok    %s: %s" % (shell, what))
        else:
            fails += 1
            print("  FAIL  %s: %s: after %r and Tab it ran %r, want %r; it showed %r" % (shell, what, typed, got, want, shown[-200:]))
    os.write(fd, b"exit\r")
    quiet(fd, 0.5, 3)
    os.close(fd)
    try:
        os.kill(pid, 9)
    except OSError:
        pass
    os.waitpid(pid, 0)
    shutil.rmtree(home, ignore_errors=True)

print()
if not ran:
    print("CANNOT RUN: none of bash, zsh and fish is on this machine")
    sys.exit(3)
print("all passed" if not fails else "%d failed" % fails)
sys.exit(1 if fails else 0)
EOF
