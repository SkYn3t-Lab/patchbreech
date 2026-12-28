// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/agent"
	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	filetext "github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// "patchbreech api" is a portal's API from a terminal or a script: a command
// for each request of it, made from the table the assistant's tools are made
// from, so that the two cannot differ. Like the tools it is a client of the
// API and of nothing else: what its key may not do, the portal refuses.

// The exit codes, which are those of "patchbreech home".
const (
	exitRefused = 1 // the portal could not be asked, or refused
	exitWrong   = 2 // the command was not typed as it has to be
)

// commandName is a tool's name as a command: list_devices is list-devices.
func commandName(name string) string { return strings.ReplaceAll(name, "_", "-") }

// typed is what a tool takes after its command, for the help.
func (t tool) typed() string {
	var out []string
	for _, a := range t.args {
		word := "--" + commandName(a.name)
		switch a.kind {
		case "string":
			word += " " + strings.ToUpper(a.name)
			if a.enum != nil {
				word = "--" + commandName(a.name) + " " + strings.Join(slices.DeleteFunc(slices.Clone(a.enum), func(e string) bool { return e == "" }), "|")
			}
		case "integer":
			word += " N"
		case "strings":
			word += " A,B"
		case "items":
			word += " KIND|NAME"
		case "software":
			word += " DO|SOURCE|NAME[|VERSION]"
		case "levels":
			word += " AREA=LEVEL,AREA=LEVEL"
		case "document":
			word += " FILE"
		}
		if !a.required {
			word = "[" + word + "]"
		}
		out = append(out, word)
	}
	if t.paged {
		out = append(out, "[--all]")
	}
	return strings.Join(out, " ")
}

// ApiOptions are the options the commands of "patchbreech api" take besides
// the three every one of them has, each once: one for every argument in the
// table, and --all.
func ApiOptions() []string {
	out := []string{"all"}
	for _, t := range tools {
		for _, a := range t.args {
			if name := commandName(a.name); !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

// ApiHelp is what "patchbreech api help" prints.
func ApiHelp() string {
	var b strings.Builder
	b.WriteString("patchbreech api asks a portal through its API, as the person who made the key.\n\nReading:\n")
	changes := false
	for _, t := range tools {
		if t.writes() && !changes {
			changes = true
			b.WriteString("\nChanging something:\n")
		}
		fmt.Fprintf(&b, "  %-19s %s\n", commandName(t.name), t.title)
	}
	b.WriteString("\nEach takes --portal ADDRESS and --api-key-file FILE, or PATCHBREECH_PORTAL and\nPATCHBREECH_API_KEY_FILE in the environment, and --ca FILE for a portal with a\ncertificate authority of its own. It prints what the portal answers, as JSON.\nA command with --help says what it does and takes.\n")
	return b.String()
}

// many is an option that may be given more than once.
type many struct {
	values *[]any
	split  bool
	// seen is set once the option was given, also with nothing in it:
	// --tags "" is the empty list, and no --tags is no list.
	seen *bool
}

func (m many) String() string { return "" }
func (m many) Set(v string) error {
	*m.seen = true
	if !m.split {
		*m.values = append(*m.values, v)
		return nil
	}
	for _, one := range strings.Split(v, ",") {
		if one = strings.TrimSpace(one); one != "" {
			*m.values = append(*m.values, one)
		}
	}
	return nil
}

// documentMost is how large a file with a document may be, which is what a
// portal takes.
const documentMost = 8 << 20

// documentFrom reads the JSON object a file holds, or standard input.
func documentFrom(name string) (map[string]any, error) {
	in := os.Stdin
	if name != "-" {
		f, err := os.Open(name)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		in = f
	}
	raw, err := io.ReadAll(io.LimitReader(in, documentMost+1))
	switch {
	case err != nil:
		return nil, err
	case len(raw) > documentMost:
		return nil, fmt.Errorf("it is larger than %d MB", documentMost>>20)
	}
	dec := json.NewDecoder(bytes.NewReader(filetext.OfFile(raw)))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("it holds no JSON object: %v", err)
	}
	if _, err := dec.Token(); err != io.EOF || doc == nil {
		return nil, fmt.Errorf("it holds more than one JSON object, or none")
	}
	return doc, nil
}

// ApiCommand is "patchbreech api".
func ApiCommand() {
	os.Exit(apiCommand(os.Args[1:], func(portal, keyFile, ca string) (*Portal, error) {
		key, given, err := hostos.SecretFrom("the API key", "--api-key-file", environ.Get("API_KEY", ""), keyFile, os.Stdin)
		switch {
		case err != nil:
			return nil, err
		case portal == "" || key == "":
			return nil, fmt.Errorf("give --portal, and --api-key-file with a file that holds a key made on the portal's account page")
		case given:
			hostos.WarnSecretGiven("the API key", "--api-key-file")
		}
		address, err := agent.CheckPortalURL(portal)
		if err != nil {
			return nil, err
		}
		client, err := agent.PortalClient(ca)
		if err != nil {
			return nil, fmt.Errorf("cannot set up the connection to the portal: %v", err)
		}
		return NewPortal(address, key, client), nil
	}, os.Stdout, os.Stderr))
}

func apiCommand(args []string, connect func(portal, keyFile, ca string) (*Portal, error), out, errs io.Writer) int {
	if len(args) == 0 || slices.Contains([]string{"help", "--help", "-help", "-h"}, args[0]) {
		io.WriteString(out, ApiHelp())
		return 0
	}
	at := slices.IndexFunc(tools, func(t tool) bool { return commandName(t.name) == commandName(args[0]) })
	if at < 0 {
		fmt.Fprintf(errs, "%q is no command of patchbreech api. \"patchbreech api help\" lists them.\n", args[0])
		return exitWrong
	}
	t := tools[at]
	name := "patchbreech api " + commandName(t.name)
	options := flag.NewFlagSet(name, flag.ContinueOnError)
	options.SetOutput(errs)
	portal := options.String("portal", environ.Get("PORTAL", ""), "address of the portal, such as https://portal.example")
	keyFile := options.String("api-key-file", environ.Get("API_KEY_FILE", ""), "a file that holds an API key of the portal; - is standard input")
	ca := options.String("ca", environ.Get("CA", ""), "file of a certificate authority to trust for the portal, besides the system's")
	all := new(bool)
	if t.paged {
		all = options.Bool("all", false, "the whole list, page after page, as one list")
	}
	given, seen := map[string]any{}, map[string]*bool{}
	for _, a := range t.args {
		about := a.about
		if a.required {
			about += " (needed)"
		}
		switch a.kind {
		case "string":
			options.Func(commandName(a.name), about, func(v string) error { given[a.name] = v; return nil })
		case "integer":
			options.Func(commandName(a.name), about, func(v string) error {
				if _, err := strconv.ParseInt(v, 10, 64); err != nil {
					return fmt.Errorf("a whole number is wanted")
				}
				given[a.name] = json.Number(v)
				return nil
			})
		case "document":
			options.Func(commandName(a.name), about+"; a file that holds it, or - for standard input", func(v string) error {
				doc, err := documentFrom(v)
				given[a.name] = doc
				return err
			})
		case "boolean":
			options.BoolFunc(commandName(a.name), about, func(v string) error {
				on, err := strconv.ParseBool(v)
				given[a.name] = on
				return err
			})
		case "strings":
			list, was := &[]any{}, new(bool)
			options.Var(many{list, true, was}, commandName(a.name), about+"; several with commas, or given again")
			given[a.name] = list
			seen[a.name] = was
		case "items":
			list := &[]any{}
			options.Var(many{list, false, new(bool)}, commandName(a.name), about+"; each as KIND|NAME, given again for each")
			given[a.name] = list
		case "software":
			list := &[]any{}
			options.Var(many{list, false, new(bool)}, commandName(a.name), about+"; each as DO|SOURCE|NAME or DO|SOURCE|NAME|VERSION, given again for each")
			given[a.name] = list
		case "levels":
			list := &[]any{}
			options.Var(many{list, true, new(bool)}, commandName(a.name), about+"; each as AREA=LEVEL, several with commas, or given again")
			given[a.name] = list
		}
	}
	options.Usage = func() {
		fmt.Fprintf(options.Output(), "%s\n    %s\n\nOptions:\n", strings.TrimSpace(name+" "+t.typed()), t.about)
		options.VisitAll(func(f *flag.Flag) { fmt.Fprintf(options.Output(), "  --%s\n      %s\n", f.Name, f.Usage) })
	}
	if slices.ContainsFunc(args[1:], func(a string) bool { return a == "--help" || a == "-help" || a == "-h" }) {
		options.SetOutput(out)
		options.Usage()
		return 0
	}
	if err := options.Parse(args[1:]); err != nil {
		return exitWrong
	}
	if options.NArg() > 0 {
		fmt.Fprintf(errs, "%s takes options alone, and %q is none: %s --help\n", name, options.Arg(0), name)
		return exitWrong
	}
	// The lists that were given, as the API takes them.
	for _, a := range t.args {
		list, ok := given[a.name].(*[]any)
		switch {
		case !ok:
		case len(*list) == 0 && !(seen[a.name] != nil && *seen[a.name]):
			delete(given, a.name)
		case a.kind == "items":
			items := []any{}
			for _, one := range *list {
				kind, what, found := strings.Cut(one.(string), "|")
				if !found || kind == "" || what == "" {
					fmt.Fprintf(errs, "--%s takes an update as KIND|NAME, such as \"apt|openssl\", and %q is none.\n", commandName(a.name), one)
					return exitWrong
				}
				items = append(items, map[string]any{"provider": kind, "name": what})
			}
			given[a.name] = items
		case a.kind == "software":
			changes := []any{}
			for _, one := range *list {
				part := strings.Split(one.(string), "|")
				if len(part) < 3 || len(part) > 4 || slices.Contains(part, "") {
					fmt.Fprintf(errs, "--%s takes DO|SOURCE|NAME or DO|SOURCE|NAME|VERSION, such as \"uninstall|apt|curl\", and %q is neither.\n", commandName(a.name), one)
					return exitWrong
				}
				change := map[string]any{"do": part[0], "source": part[1], "name": part[2]}
				if len(part) == 4 {
					change["version"] = part[3]
				}
				changes = append(changes, change)
			}
			given[a.name] = changes
		case a.kind == "levels":
			held := map[string]any{}
			for _, one := range *list {
				area, level, found := strings.Cut(one.(string), "=")
				if !found || area == "" || level == "" {
					fmt.Fprintf(errs, "--%s takes each permission as AREA=LEVEL, such as devices=read, and %q is none.\n", commandName(a.name), one)
					return exitWrong
				}
				held[area] = level
			}
			given[a.name] = held
		default:
			given[a.name] = *list
		}
	}
	if err := t.check(given); err != nil {
		fmt.Fprintf(errs, "%s. %s --help says what it takes.\n", strings.ReplaceAll(err.Error(), "_", "-"), name)
		return exitWrong
	}
	p, err := connect(*portal, *keyFile, *ca)
	if err != nil {
		fmt.Fprintln(errs, "patchbreech api: "+err.Error())
		return exitRefused
	}
	ctx := context.Background()
	if _, set := given["limit"]; *all && !set {
		given["limit"] = json.Number("500") // the portal's own page, so the fewest requests
	}
	answer, err := p.call(ctx, t, given)
	var whole []json.RawMessage
	for err == nil && *all {
		var page struct {
			Next   string            `json:"next_after"`
			Result []json.RawMessage `json:"result"`
		}
		if err = json.Unmarshal([]byte(answer), &page); err != nil {
			break
		}
		whole = append(whole, page.Result...)
		if page.Next == "" {
			b, _ := json.Marshal(whole)
			if whole == nil {
				b = []byte("[]")
			}
			answer = string(b)
			break
		}
		given["after"] = page.Next
		answer, err = p.call(ctx, t, given)
	}
	if err != nil {
		fmt.Fprintln(errs, err.Error())
		return exitRefused
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, []byte(answer), "", "  ") != nil {
		pretty.Reset()
		pretty.WriteString(answer)
	}
	pretty.WriteByte('\n')
	out.Write(pretty.Bytes())
	return 0
}
