// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"runtime/metrics"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// Numbers for a monitoring system, and an address that says whether the
// portal is well.
//
// The numbers are in the text format of Prometheus, version 0.0.4, which
// most monitoring systems read. They are the Dashboard's own counts, so a
// chart elsewhere and the page never disagree, and they are read with an API
// key like everything else: how many machines lack a security fix is nothing
// to tell a stranger. The health address needs no key and says one thing:
// whether the portal can save what it is told.

const metricsKind = "text/plain; version=0.0.4; charset=utf-8"

// began is when this program was started.
var began = time.Now()

// apiText is an answer of the API that is no JSON.
type apiText struct{ kind, body string }

// metric is one line of a number: its labels, name and value in turn, and
// the number.
type metric struct {
	labels []string
	value  float64
}

func number(n int) []metric { return []metric{{value: float64(n)}} }

// numbered is a count by name as the lines of one number, in order.
func numbered(label string, by map[string]int) []metric {
	var out []metric
	for _, name := range slices.Sorted(maps.Keys(by)) {
		out = append(out, metric{[]string{label, name}, float64(by[name])})
	}
	return out
}

var metricLabel = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func writeMetric(b *strings.Builder, name, kind, help string, lines []metric) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
	for _, m := range lines {
		b.WriteString(name)
		for i := 0; i+1 < len(m.labels); i += 2 {
			before := ","
			if i == 0 {
				before = "{"
			}
			b.WriteString(before + m.labels[i] + `="` + metricLabel.Replace(m.labels[i+1]) + `"`)
		}
		if len(m.labels) > 0 {
			b.WriteByte('}')
		}
		b.WriteString(" " + strconv.FormatFloat(m.value, 'f', -1, 64) + "\n")
	}
}

// overview is the Dashboard's counts of the devices a key may see.
func (v apiView) overview() overview {
	jobs, tasks := v.jobs()
	o := buildOverviewWith(v.devices(), tasks, 0, time.Now(), v.p.Cfg().StuckDays)
	o.Policies = policiesInTrouble(jobs)
	o.Uncovered = v.gaps().Devices
	return o
}

// metrics is every number, for the devices the key may see. What is about
// the portal itself is left out for a key that is for some devices.
func (v apiView) metrics() string {
	var b strings.Builder
	gauge := func(name, help string, lines []metric) {
		writeMetric(&b, "patchbreech_"+name, "gauge", help, lines)
	}
	o := v.overview()
	gauge("devices", "Devices, by whether they report.", numbered("state", map[string]int{"reporting": o.Reporting, "not_reporting": o.Silent, "waiting_for_a_first_report": o.Waiting}))
	gauge("devices_up_to_date", "Reporting devices with every kind of update checked, nothing pending and no restart owed.", number(o.Current))
	gauge("devices_with_updates_pending", "Reporting devices with an update pending.", number(o.Pending))
	gauge("devices_with_security_fixes_pending", "Reporting devices with a security fix pending.", number(o.Security))
	gauge("devices_needing_a_restart", "Reporting devices that need a restart.", number(o.Restart))
	gauge("devices_with_something_not_checked", "Reporting devices whose last scan could not check some kind of update.", number(o.Unchecked))
	gauge("devices_with_updates_waiting_too_long", "Reporting devices on which an update has waited as many days as the setting says, or longer.", number(o.Stuck))
	if times, err := v.p.patchingTimes(v.devices(), fixSpanUsual, v.now); err == nil {
		late, _ := times.late()
		gauge("security_fixes_past_deadline", "Security fixes that devices wait for longer than their deadline.", number(late))
	}
	gauge("devices_with_updates_nothing_installs", "Reporting devices with a pending update that no policy installs.", number(o.Uncovered))
	kinds := map[string]int{}
	for _, k := range o.Kinds {
		kinds[k.Name] = k.Updates
	}
	gauge("updates_pending", "Updates pending on reporting devices, by kind.", numbered("kind", kinds))
	if v.reads(areaVulns) {
		rated, used := map[string]int{"critical": 0, "important": 0, "moderate": 0, "low": 0, "not rated": 0}, 0
		known := v.p.known()
		for _, one := range v.vulns() {
			rated[severityLabel(one.Severity)]++
			if known[one.ID] {
				used++
			}
		}
		gauge("vulnerabilities_pending", "Published vulnerabilities that a pending update fixes, by rating.", numbered("rated", rated))
		gauge("vulnerabilities_exploited_pending", "Those of them that attackers are known to use.", number(used))
	}
	gauge("policies_needing_attention", "Policies that are not doing their work.", number(o.Policies))
	gauge("runs_last_seven_days", "Runs of jobs on devices in the last seven days, by how they ended.", numbered("ended", map[string]int{"cleanly": o.Done, "not_cleanly": o.Failed, "not_yet": o.Open}))
	if v.g.Key.Scope.limited() {
		return b.String()
	}
	v.p.mu.Lock()
	saving, refused := 1, v.p.refused
	if v.p.down != "" {
		saving = 0
	}
	v.p.mu.Unlock()
	gauge("portal_info", "The portal's version.", []metric{{[]string{"version", version.Version}, 1}})
	gauge("portal_start_time_seconds", "When the portal was started, in seconds since 1970.", []metric{{value: float64(began.Unix())}})
	gauge("portal_can_save", "1 while the portal's database answers, 0 while it does not and nothing can be changed.", number(saving))
	gauge("portal_memory_bytes", "Memory the portal holds.", []metric{{value: memoryHeld()}})
	writeMetric(&b, "patchbreech_portal_failed_attempts_total", "counter", "Sign-ins, API keys and enrollments refused since the portal was started.", []metric{{value: float64(refused)}})
	return b.String()
}

func memoryHeld() float64 {
	of := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	metrics.Read(of)
	if of[0].Value.Kind() != metrics.KindUint64 || of[1].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return float64(of[0].Value.Uint64() - of[1].Value.Uint64())
}

// webHealth answers whether the portal is well, to anybody: what puts
// requests on a portal or restarts it asks here. It asks the database
// nothing itself, which the portal does every few seconds, so asking often
// costs nothing.
func (p *Portal) webHealth(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		down := p.down != ""
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		said := map[string]string{"status": "ok"}
		if down {
			w.Header().Set("Retry-After", "5")
			w.WriteHeader(http.StatusServiceUnavailable)
			said = map[string]string{"status": "down", "why": "the database does not answer, so nothing can be saved"}
		}
		json.NewEncoder(w).Encode(said)
	})
}
