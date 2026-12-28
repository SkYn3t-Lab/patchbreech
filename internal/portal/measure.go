// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net"
	"net/http"
	"net/http/pprof"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// measuring serves Go's own profiler, for finding out where a slow page
// spends its time: a portal started with PATCHBREECH_PROFILE=127.0.0.1:6060
// answers on that address under /debug/pprof/. A profile shows what the
// portal holds in memory, so the address must be one only this machine can
// reach, and anything else is refused. It is a listener of its own: nothing
// of it is reachable through the portal's own address.
func measuring(addr string) {
	if addr == "" {
		return
	}
	host, _, err := net.SplitHostPort(addr)
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
		logs.Logf("warn", "The profiler was not started: PATCHBREECH_PROFILE must be an address only this machine can reach, such as 127.0.0.1:6060")
		return
	}
	// Not the portal's own routes: nothing here is reachable through them.
	profiler := http.NewServeMux()
	profiler.HandleFunc("/debug/pprof/", pprof.Index)
	profiler.HandleFunc("/debug/pprof/profile", pprof.Profile)
	profiler.HandleFunc("/debug/pprof/trace", pprof.Trace)
	srv := &http.Server{Addr: addr, Handler: profiler, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		logs.Logf("info", "Go's profiler answers on "+addr+"/debug/pprof/")
		if err := srv.ListenAndServe(); err != nil {
			logs.Logf("warn", "The profiler stopped: "+err.Error())
		}
	}()
}
