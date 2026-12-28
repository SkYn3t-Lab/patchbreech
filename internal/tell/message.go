// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package tell

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/template"
	"unicode"
	"unicode/utf8"
)

// The message is Go's text/template over the report. The data has the shape
// Watchtower's report templates are written for: .Report with its lists,
// .Title and .Host. There are no log entries, so .Entries is always empty.
type templateData struct {
	Title   string
	Host    string
	Report  *Report
	Entries []any
}

const defaultTemplate = `{{- with .Report -}}
{{len .Scanned}} scanned, {{len .Updated}} updated, {{len .Failed}} failed, {{len .Skipped}} skipped, {{len .Stale}} waiting
{{- range .Updated}}
- {{.Name}} ({{.ImageName}}): {{.CurrentImageID.ShortID}} updated to {{.LatestImageID.ShortID}}{{with .Changelog}} {{.}}{{end}}
{{- end}}
{{- range .Stale}}
- {{.Name}} ({{.ImageName}}): an update waits{{with .Error}}: {{.}}{{end}}{{with .Changelog}} {{.}}{{end}}
{{- end}}
{{- range .Skipped}}
- {{.Name}} ({{.ImageName}}): skipped{{with .Error}}: {{.}}{{end}}
{{- end}}
{{- range .Failed}}
- {{.Name}} ({{.ImageName}}): failed: {{.Error}}
{{- end}}
{{- end}}`

// renderedMost bounds what a template may write: one that loops is stopped.
const renderedMost = 256 << 10

// parseTemplate reads a template, with the helper functions Watchtower's
// templates have.
func parseTemplate(text string) (*template.Template, error) {
	return template.New("message").Funcs(template.FuncMap{
		"ToUpper": strings.ToUpper,
		"ToLower": strings.ToLower,
		"Title": func(s string) string {
			start := true
			return strings.Map(func(r rune) rune {
				if start {
					r = unicode.ToTitle(r)
				}
				start = unicode.IsSpace(r)
				return r
			}, s)
		},
		"ToJSON": func(v any) (string, error) {
			b, err := json.MarshalIndent(v, "", "  ")
			return string(b), err
		},
		"HasKey": func(m map[string]any, key string) bool { _, ok := m[key]; return ok },
		"FormatDiskSpace": func(n int64) string {
			units := []string{"B", "KB", "MB", "GB", "TB"}
			f, i := float64(n), 0
			for f >= 1024 && i < len(units)-1 {
				f, i = f/1024, i+1
			}
			return strconv.FormatFloat(f, 'f', min(i, 1), 64) + " " + units[i]
		},
	}).Parse(text)
}

type bounded struct{ b strings.Builder }

func (w *bounded) Write(p []byte) (int, error) {
	if w.b.Len()+len(p) > renderedMost {
		return 0, fmt.Errorf("the message is longer than %d bytes", renderedMost)
	}
	return w.b.Write(p)
}

func render(t *template.Template, d templateData) (string, error) {
	var w bounded
	if err := t.Execute(io.Writer(&w), d); err != nil {
		return "", err
	}
	return strings.TrimSpace(w.b.String()), nil
}

// split cuts a message into pieces of no more than most characters, or
// bytes when inBytes is set, at the ends of lines where it can.
func split(text string, most int, inBytes bool) []string {
	size := utf8.RuneCountInString
	if inBytes {
		size = func(s string) int { return len(s) }
	}
	var out []string
	for size(text) > most {
		cut, n := 0, 0
		for i, r := range text {
			w := 1
			if inBytes {
				w = utf8.RuneLen(r)
			}
			if n+w > most {
				break
			}
			n, cut = n+w, i+utf8.RuneLen(r)
		}
		if line := strings.LastIndexByte(text[:cut], '\n'); line > 0 {
			cut = line
		}
		out = append(out, text[:cut])
		text = strings.TrimPrefix(text[cut:], "\n")
	}
	if text != "" {
		out = append(out, text)
	}
	return out
}

// Porcelain writes the run for a program to read. "v1" is one line for each
// container; "json" is the document Watchtower's maintained fork describes
// (configuration, "Programmatic Output").
func Porcelain(w io.Writer, form string, r *Report) error {
	switch form {
	case "v1":
		if len(r.Containers) == 0 {
			_, err := fmt.Fprintln(w, "no containers matched filter")
			return err
		}
		for _, c := range r.Containers {
			line := c.Name + " (" + c.ImageName + "): " + c.State
			if c.Error != "" {
				line += " Error: " + strings.Join(strings.Fields(c.Error), " ")
			}
			if _, err := fmt.Fprintln(w, line); err != nil {
				return err
			}
		}
		return nil
	case "json":
		type row struct {
			Name      string `json:"name"`
			Image     string `json:"image"`
			ImageID   string `json:"image_id"`
			Latest    string `json:"latest_image_id"`
			State     string `json:"state"`
			Available bool   `json:"update_available"`
			Error     string `json:"error,omitempty"`
			Changelog string `json:"changelog,omitempty"`
		}
		rows := []row{}
		for _, c := range r.Containers {
			rows = append(rows, row{c.Name, c.ImageName, c.CurrentImageID.ShortID(), c.LatestImageID.ShortID(), c.State, c.State == Stale, c.Error, c.Changelog})
		}
		return json.NewEncoder(w).Encode(map[string]any{"containers": rows})
	}
	return fmt.Errorf("porcelain %q is not one of v1 and json", form)
}
