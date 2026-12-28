// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package complete finishes what somebody types in a shell: the Tab key after
// "patchbreech" and the words behind it. Each shell is given a few lines that
// ask this program what may come next, so the commands and options are known
// in one place and a new one needs no new script.
package complete

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

// Option is an option of a command: whether a value follows it, and the
// values, when they are known.
type Option struct {
	Name  string // without its dashes
	Takes bool
	Of    []string
}

// Command is a word that is typed, with what may follow it: further commands,
// other words, and options.
type Command struct {
	Name    string
	Then    []Command
	Words   []string
	Options []Option
}

// Shells are those there is a script for.
var Shells = []string{"bash", "zsh", "fish", "powershell"}

// Next is what may be typed after the words before, of which typed is the
// beginning. Nothing leaves it to the shell, which then offers files.
func Next(program Command, before []string, typed string) []string {
	at, given := program, map[string]bool{}
	for i := 0; i < len(before); i++ {
		word := before[i]
		if strings.HasPrefix(word, "-") {
			name, _, whole := strings.Cut(strings.TrimLeft(word, "-"), "=")
			given[name] = true
			o := slices.IndexFunc(at.Options, func(o Option) bool { return o.Name == name })
			if o < 0 || !at.Options[o].Takes || whole {
				continue
			}
			if i++; i == len(before) {
				return begin(at.Options[o].Of, typed)
			}
			continue
		}
		if n := slices.IndexFunc(at.Then, func(c Command) bool { return c.Name == word }); n >= 0 {
			at = at.Then[n]
		} else if len(at.Then) > 0 {
			return nil // no command of this program
		}
	}
	var out []string
	for _, c := range at.Then {
		out = append(out, c.Name)
	}
	out = append(out, at.Words...)
	if len(at.Then) == 0 || strings.HasPrefix(typed, "-") {
		for _, o := range at.Options {
			if !given[o.Name] {
				out = append(out, "--"+o.Name)
			}
		}
	}
	return begin(out, typed)
}

func begin(words []string, typed string) []string {
	var out []string
	for _, w := range words {
		if w != "" && strings.HasPrefix(w, typed) {
			out = append(out, w)
		}
	}
	return out
}

// The scripts. Each hands over the word being typed first, behind an equals
// sign because Windows PowerShell drops an empty argument, then the finished
// words before it.
var scripts = map[string]string{
	"bash": `# patchbreech for bash: put this line into ~/.bashrc
#   source <(patchbreech completion bash)
_patchbreech() {
  local IFS=$'\n'
  COMPREPLY=($("$1" completion words "=$2" "${COMP_WORDS[@]:1:COMP_CWORD-1}" 2>/dev/null))
}
complete -o default -F _patchbreech patchbreech
`,
	"zsh": `# patchbreech for zsh: put this line into ~/.zshrc, after compinit
#   source <(patchbreech completion zsh)
_patchbreech() {
  local -a found
  found=("${(@f)$("${words[1]}" completion words "=${words[CURRENT]}" "${(@)words[2,CURRENT-1]}" 2>/dev/null)}")
  if [[ -n "${found[1]}" ]]; then
    compadd -a found
  else
    _files
  fi
}
compdef _patchbreech patchbreech
`,
	"fish": `# patchbreech for fish: keep this as ~/.config/fish/completions/patchbreech.fish
#   patchbreech completion fish > ~/.config/fish/completions/patchbreech.fish
function __patchbreech_next
    set -l before (commandline -opc)
    patchbreech completion words "="(commandline -ct) $before[2..-1] 2>/dev/null
end
complete -c patchbreech -a '(__patchbreech_next)'
`,
	"powershell": `# patchbreech for PowerShell: put this line into the file $PROFILE names
#   patchbreech completion powershell | Out-String | Invoke-Expression
Register-ArgumentCompleter -Native -CommandName patchbreech, patchbreech.exe -ScriptBlock {
    param($typed, $line, $at)
    $before = @($line.CommandElements | Select-Object -Skip 1 | Where-Object { $_.Extent.EndOffset -lt $at } | ForEach-Object { $_.Extent.Text })
    patchbreech completion words "=$typed" $before 2>$null | ForEach-Object {
        [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_)
    }
}
`,
}

const usage = `patchbreech completion SHELL prints what makes the Tab key finish patchbreech's
commands and options in that shell: bash, zsh, fish or powershell.

  bash         source <(patchbreech completion bash)              in ~/.bashrc
  zsh          source <(patchbreech completion zsh)               in ~/.zshrc, after compinit
  fish         patchbreech completion fish > ~/.config/fish/completions/patchbreech.fish
  powershell   patchbreech completion powershell | Out-String | Invoke-Expression
                                                                  in the file $PROFILE names
`

// Run is "patchbreech completion", and answers with its exit status.
func Run(program Command, args []string, out, errs io.Writer) int {
	switch {
	case len(args) > 1 && args[0] == "words" && strings.HasPrefix(args[1], "="):
		for _, w := range Next(program, args[2:], args[1][1:]) {
			fmt.Fprintln(out, w)
		}
	case len(args) == 1 && scripts[args[0]] != "":
		fmt.Fprint(out, scripts[args[0]])
	case len(args) == 1 && slices.Contains([]string{"help", "--help", "-help", "-h"}, args[0]):
		fmt.Fprint(out, usage)
	default:
		fmt.Fprint(errs, usage)
		return 2
	}
	return 0
}
