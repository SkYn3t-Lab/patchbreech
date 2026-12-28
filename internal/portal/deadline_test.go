// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/postgres"
)

// TestEveryDatabaseCallHasADeadline reads the portal's source and fails if a
// context could reach the database client without a deadline. A call
// without one waits for ever on a server that is stuck or a path that is
// dead, and holds its connection all that time.
//
// Every context the portal makes is made from context.Background, so the
// rule checked is this: in the portal's files, context.Background() and
// context.TODO() appear only as what context.WithTimeout or
// context.WithDeadline is given. The one exception is named here: the
// context that ends when the program is told to stop, which is given to
// nothing that talks to the database.
func TestEveryDatabaseCallHasADeadline(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) < 10 {
		t.Skipf("CANNOT RUN: the portal's source is not beside this test (%d files): run it with go test in internal/portal", len(files))
	}
	allowed := map[string]string{"portal.go": "signal.NotifyContext"}
	isCall := func(n ast.Node, pkg string, names ...string) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || id.Name != pkg {
			return false
		}
		for _, name := range names {
			if sel.Sel.Name == name {
				return true
			}
		}
		return false
	}
	seen := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		tree, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		var stack []ast.Node
		ast.Inspect(tree, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			if isCall(n, "context", "Background", "TODO") {
				seen++
				parent := stack[len(stack)-1]
				call, _ := parent.(*ast.CallExpr)
				switch {
				case call != nil && len(call.Args) > 0 && call.Args[0] == n && isCall(parent, "context", "WithTimeout", "WithDeadline"):
				case call != nil && isCall(parent, "signal", "NotifyContext") && allowed[file] == "signal.NotifyContext":
				default:
					t.Errorf("%s: a context is made here that has no deadline. Give it one with context.WithTimeout, so that nothing waits on the database for ever", fset.Position(n.Pos()))
				}
			}
			stack = append(stack, n)
			return true
		})
	}
	if seen < 8 {
		t.Errorf("only %d contexts were found in the portal's source: this test no longer reads what it is meant to", seen)
	}
}

// deadlined is a way to the database that refuses a call whose context has
// no deadline, for the tests that write and read through one.
type deadlined struct{ q postgres.Querier }

func (d deadlined) need(ctx context.Context) error {
	if _, ok := ctx.Deadline(); !ok {
		return errNoDeadline
	}
	return nil
}

var errNoDeadline = errors.New("a call to the database was made with a context that has no deadline")

func (d deadlined) Exec(ctx context.Context, sql string, args ...any) (postgres.Result, error) {
	if err := d.need(ctx); err != nil {
		return postgres.Result{}, err
	}
	return d.q.Exec(ctx, sql, args...)
}

func (d deadlined) Query(ctx context.Context, sql string, args ...any) (*postgres.Rows, error) {
	if err := d.need(ctx); err != nil {
		return nil, err
	}
	return d.q.Query(ctx, sql, args...)
}

func (d deadlined) QueryRow(ctx context.Context, sql string, args ...any) *postgres.Row {
	if err := d.need(ctx); err != nil {
		return &postgres.Row{Err: err}
	}
	return d.q.QueryRow(ctx, sql, args...)
}

// TestDeadlinedRefuses proves the guard above is one.
func TestDeadlinedRefuses(t *testing.T) {
	d := deadlined{}
	if d.need(context.Background()) == nil {
		t.Error("a context with no deadline was let through")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if d.need(ctx) != nil {
		t.Error("a context with a deadline was refused")
	}
}
