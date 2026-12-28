// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// The lines are as a Windows 11 printed them: an application with its name in
// the manifest, one with the name of a text, a codec no menu lists, one that
// is here in two versions, and lines that are none.
func TestParseStoreApps(t *testing.T) {
	line := func(f ...string) string { return strings.Join(append([]string{"app"}, f...), "\t") + "\r\n" }
	all := parseStoreApps(line("Example.Todos", "2.148.1.0", "True", `C:\Apps\Todos_2`, "ms-resource:app_name") +
		line("Example.Plain", "1.0.0.0", "True", `C:\Apps\Plain`, "Plain  Notes") +
		line("Example.Codec", "1.2.0.0", "False", `C:\Apps\Codec`, "ms-resource:AppStoreName") +
		line("Example.Todos", "2.90.0.0", "True", `C:\Apps\Todos_1`, "ms-resource:app_name") +
		line("Example.Bad;Name", "1.0", "True", `C:\x`, "x") + "a warning\r\n")
	if len(all) != 3 || all[0].version != "2.148.1.0" || all[2].listed {
		t.Fatalf("got %+v", all)
	}
	read := func(address string) (string, error) {
		if !strings.HasPrefix(address, "@{") || !strings.HasSuffix(address, "resources.pri?ms-resource://Example.Todos/Resources/app_name}") {
			return "", errors.New("no such text")
		}
		return "Example To Do", nil
	}
	if got := all[0].appName(read); got != "Example To Do" {
		t.Errorf("a named text gives %q", got)
	}
	if got := all[1].appName(read); got != "Plain Notes" {
		t.Errorf("a name in the manifest gives %q", got)
	}
	if got := all[2].appName(read); got != "Codec" {
		t.Errorf("a text that cannot be read gives %q", got)
	}
}

func TestTextAddress(t *testing.T) {
	for resource, want := range map[string]string{
		"ms-resource:AppName":                           "ms-resource://A.B/Resources/AppName",
		"ms-resource:Lens/Resources/AppName":            "ms-resource://A.B/Lens/Resources/AppName",
		"ms-resource:/Lens/AppName":                     "ms-resource://A.B/Lens/AppName",
		"ms-resource://A.Phone/Phone/Resources/AppName": "ms-resource://A.Phone/Phone/Resources/AppName",
	} {
		if got := textAddress("A.B", "f", resource); got != "@{"+filepath.Join("f", "resources.pri")+"?"+want+"}" {
			t.Errorf("%s is looked up at %s", resource, got)
		}
	}
}

const storeTodosAnswer = `{"Products":[{"ProductId":"9NBLGGH5R558","DisplaySkuAvailabilities":[{"Sku":{"Properties":{"Packages":[
	{"PackageFullName":"Example.Todos_2.0.0.0_neutral_~_abcdefghjkmnp","PackageRank":30001,"PlatformDependencies":[{"PlatformName":"Windows.Desktop","MinVersion":2814750438195200}]}]}}}]}]}`

// removing answers the scripts that take an application off and install it.
type removing struct {
	said string
	err  error
	ran  []string
}

func (m *removing) Run(_ context.Context, name string, args ...string) (string, error) {
	m.ran = append(m.ran, name+" "+strings.Join(args[6:], " "))
	if len(args) > 6 && args[6] == "-Want" {
		return "windows\t10.0.26200.0\r\nended\tExample.Todos_abcdefghjkmnp\tCompleted\t0x00000000\t\r\npackage\tExample.Todos_abcdefghjkmnp\t2.0.0.0\tMain\tX64\r\n", nil
	}
	return m.said, m.err
}

// One that everybody had is taken off and put back for everybody; what Windows
// refuses or says nothing about is not called uninstalled.
func TestStoreRemoveAndPutBack(t *testing.T) {
	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("value") != "Example.Todos_abcdefghjkmnp" {
			t.Errorf("the catalog was asked for %s", r.URL.RawQuery)
		}
		fmt.Fprint(w, storeTodosAnswer)
	}))
	defer catalog.Close()
	m := &removing{said: "family\tExample.Todos_abcdefghjkmnp\r\nhad\tS-1-5-21-1\r\nhad\tS-1-5-21-2\r\neverybody\r\ngone\r\n"}
	p := storeProvider{x: m, catalog: catalog.URL, kept: &storeKept{File: filepath.Join(t.TempDir(), "store")}}
	app := Removal{Kind: StoreKind, Name: "Example.Todos"}
	if _, err := p.PutBack(context.Background(), app); err == nil {
		t.Error("one that was never taken off here is installed")
	}
	if out, err := p.Remove(context.Background(), app); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if was := p.kept.Read().Removed["Example.Todos"]; !was.Everybody || len(was.Had) != 2 || was.Family != "Example.Todos_abcdefghjkmnp" {
		t.Errorf("it is kept as %+v", was)
	}
	if out, err := p.PutBack(context.Background(), app); err != nil {
		t.Errorf("%v: %s", err, out)
	}
	if last := m.ran[len(m.ran)-1]; last != "powershell -Want Example.Todos_abcdefghjkmnp=9NBLGGH5R558=all" {
		t.Errorf("the Store was asked with %q", last)
	}

	m.said = "family\tExample.Todos_abcdefghjkmnp\r\n"
	if _, err := p.Remove(context.Background(), app); err == nil {
		t.Error("it is called gone when Windows did not say so")
	}
	m.err = errors.New("Example.Todos is a part of Windows.")
	if _, err := p.Remove(context.Background(), app); err == nil {
		t.Error("a refusal is not told")
	}
	ran := len(m.ran)
	for _, name := range []string{"", "*", "Example.*", "-AllUsers", "a b"} {
		if _, err := p.Remove(context.Background(), Removal{Kind: StoreKind, Name: name}); err == nil || len(m.ran) != ran {
			t.Errorf("%q was handed to Windows", name)
		}
	}
}
