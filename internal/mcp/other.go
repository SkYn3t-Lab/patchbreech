// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package mcp

import "context"

// Tool is a tool of another part of the program than the portal's API, which
// carries a call out itself.
type Tool struct {
	Name, Title, About   string
	Changes, Destructive bool
	Args                 []Arg
}

// Arg is one argument of such a tool. Kind is string, integer, boolean or
// strings, and Enum the words a string may be.
type Arg struct {
	Name, Kind, About string
	Required          bool
	Enum              []string
}

// NewFor is a server of those tools, with what an assistant is told of them.
// do carries out a call whose arguments were held to what its tool takes.
func NewFor(instructions string, all []Tool, do func(ctx context.Context, name string, args map[string]any) (string, error)) *Server {
	s := &Server{instructions: instructions, running: map[string]context.CancelFunc{}}
	for _, t := range all {
		in := tool{name: t.Name, title: t.Title, about: t.About, method: "GET", destructive: t.Destructive}
		if t.Changes {
			in.method, in.about = "POST", "CHANGES SOMETHING. "+t.About
		}
		for _, a := range t.Args {
			in.args = append(in.args, arg{name: a.Name, kind: a.Kind, about: a.About, required: a.Required, enum: a.Enum})
		}
		s.tools = append(s.tools, in)
	}
	s.ask = func(ctx context.Context, t tool, args map[string]any) (string, error) {
		if err := t.check(args); err != nil {
			return "", err
		}
		return do(ctx, t.name, args)
	}
	return s
}
