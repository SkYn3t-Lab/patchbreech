// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package gateway is the proxy that machines with no direct way out use to
// reach the places updates come from, and a mirror for container registries.
package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// Gateway is a proxy that machines with no direct way out use to reach
// their package repositories and the portal. Package files, which never
// change once published, are kept and served again, so a hundred machines
// download each one once.
type Gateway struct {
	cache    string
	limit    int64        // bytes the cache may hold
	clients  []*net.IPNet // who may use the gateway
	allow    []string     // destination domains; empty means any public one
	portal   string       // the portal's host and port, always allowed
	upstream *http.Client
	// following is for the mirror: it follows a repository's redirects
	// itself, each hop checked like any other destination.
	following *http.Client
	reg       registryMirror // the mirror for container registries

	mu                                    sync.Mutex
	hits, misses, passed, tunnels, denied atomic.Int64
	saved                                 atomic.Int64 // bytes served from the cache
}

var errRefused = errors.New("the gateway does not allow that destination")

// packageFile reports whether a path names a published package: a file
// whose contents are fixed for good, and so safe to keep. Indexes and
// release files change under the same name and are never kept.
func packageFile(path string) bool {
	path = strings.ToLower(path)
	for _, ext := range []string{".deb", ".udeb", ".ddeb", ".rpm", ".drpm", ".apk", ".ipk", ".pkg.tar.zst", ".pkg.tar.xz", ".msu", ".cab", ".msi", ".msp", ".esd", ".psf"} {
		if strings.HasSuffix(path, ext) {
			return true
		}
	}
	return false
}

// allowed decides whether the gateway will connect to an address on behalf
// of a client. Private and local addresses are refused, so the gateway
// cannot be used to reach into the network it sits on; the portal is the
// one exception.
func (g *Gateway) allowed(host, port string, ip net.IP) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if g.portal != "" && net.JoinHostPort(host, port) == g.portal {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	if len(g.allow) == 0 {
		return true
	}
	for _, d := range g.allow {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

func (g *Gateway) client(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if err != nil || ip == nil {
		return false
	}
	for _, n := range g.clients {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// dial connects to the first allowed address of a host. Checking the very
// address that is then dialed means a name cannot answer with a public
// address for the check and a private one for the connection.
func (g *Gateway) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	// A name can have several addresses, and the first is not always the
	// one that answers. Each allowed address is tried in turn.
	failed := errRefused
	for _, ip := range ips {
		if !g.allowed(host, port, ip.IP) {
			continue
		}
		conn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
		if err == nil {
			return conn, nil
		}
		failed = err
	}
	return nil, failed
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Host == "" && r.URL.Path == "/status":
		g.status(w)
	case !g.client(r):
		g.denied.Add(1)
		logs.Mark(w, "refused: this address may not use the gateway")
		http.Error(w, "this address may not use the gateway", http.StatusForbidden)
	case r.Method == http.MethodConnect:
		g.tunnel(w, r)
	case r.URL.Scheme == "http" && r.URL.Host != "":
		g.fetch(w, r)
	case r.URL.Host == "" && strings.HasPrefix(r.URL.Path, "/mirror/"):
		g.mirror(w, r)
	case r.URL.Host == "" && len(g.reg.names) > 0 && (r.URL.Path == "/v2" || strings.HasPrefix(r.URL.Path, "/v2/")):
		g.registry(w, r)
	default:
		http.Error(w, "this is a proxy: configure it as one", http.StatusBadRequest)
	}
}

// tunnel carries an encrypted connection through untouched. Only the usual
// HTTPS port is allowed, and the portal's own.
func (g *Gateway) tunnel(w http.ResponseWriter, r *http.Request) {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil || (port != "443" && net.JoinHostPort(strings.ToLower(host), port) != g.portal) {
		g.denied.Add(1)
		logs.Mark(w, "refused: a tunnel may go only to port 443 or to the portal")
		http.Error(w, errRefused.Error(), http.StatusForbidden)
		return
	}
	up, err := g.dial(r.Context(), "tcp", r.Host)
	if errors.Is(err, errRefused) {
		g.denied.Add(1)
		logs.Mark(w, "refused: the destination is private or not on the list")
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	if err != nil {
		logs.Mark(w, "unreachable: "+err.Error())
		http.Error(w, "the destination could not be reached: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer up.Close()
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "cannot tunnel", http.StatusInternalServerError)
		return
	}
	down, rw, err := hj.Hijack()
	if err != nil {
		return
	}
	defer down.Close()
	down.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
	from := io.Reader(rw.Reader)
	// The portal may sit behind a proxy that serves other sites from the
	// same private address. An encrypted connection cannot be read, but
	// its first message names the site it is for, in the clear: a tunnel
	// to the portal's address is carried only if it names the portal.
	if private := net.JoinHostPort(strings.ToLower(host), port) == g.portal; private {
		down.SetReadDeadline(time.Now().Add(15 * time.Second))
		hello, name := clientHello(rw.Reader)
		down.SetReadDeadline(time.Time{})
		// A portal reached by address has no name to ask for.
		portalHost, _, _ := net.SplitHostPort(g.portal)
		if net.ParseIP(portalHost) != nil {
			portalHost = ""
		}
		if name != portalHost {
			g.denied.Add(1)
			logs.Logf("warn", "Tunnel cut off: it asked the portal's address for another site", "site", name, "from", gatewayFrom(r))
			return
		}
		from = io.MultiReader(bytes.NewReader(hello), rw.Reader)
	}
	g.tunnels.Add(1)
	logs.Mark(w, "tunnel")
	done := make(chan struct{}, 2)
	go func() { io.Copy(up, from); done <- struct{}{} }()
	go func() { io.Copy(down, up); done <- struct{}{} }()
	<-done
}

// clientHello reads the first message of an encrypted connection and
// returns it with the name of the site it asks for. The name is empty if
// the message is not one, is too large to be one, or names no site.
func clientHello(r io.Reader) (raw []byte, name string) {
	head := make([]byte, 5)
	if _, err := io.ReadFull(r, head); err != nil || head[0] != 22 {
		return nil, ""
	}
	size := int(head[3])<<8 | int(head[4])
	if size > 16384 {
		return nil, ""
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, ""
	}
	return append(head, body...), serverName(body)
}

// serverName finds the site name in a TLS client hello.
func serverName(b []byte) string {
	// skip moves past a field whose length is held in its first n bytes.
	skip := func(n int) bool {
		if len(b) < n {
			return false
		}
		size := 0
		for _, c := range b[:n] {
			size = size<<8 | int(c)
		}
		if len(b) < n+size {
			return false
		}
		b = b[n+size:]
		return true
	}
	// Handshake type 1, a three-byte length, the version and the random.
	if len(b) < 38 || b[0] != 1 {
		return ""
	}
	b = b[38:]
	// Session, cipher suites, compression methods.
	if !skip(1) || !skip(2) || !skip(1) || len(b) < 2 {
		return ""
	}
	if all := int(b[0])<<8 | int(b[1]); len(b) >= 2+all {
		b = b[2 : 2+all]
	} else {
		return ""
	}
	for len(b) >= 4 {
		kind, size := int(b[0])<<8|int(b[1]), int(b[2])<<8|int(b[3])
		if len(b) < 4+size {
			return ""
		}
		ext := b[4 : 4+size]
		b = b[4+size:]
		if kind != 0 {
			continue
		}
		// A list length, then entries of type, length, name. Type 0 is a host name.
		if len(ext) < 5 || ext[2] != 0 {
			return ""
		}
		if n := int(ext[3])<<8 | int(ext[4]); len(ext) >= 5+n {
			return strings.ToLower(string(ext[5 : 5+n]))
		}
		return ""
	}
	return ""
}

func (g *Gateway) entry(u *url.URL) string {
	return filepath.Join(g.cache, hostos.HashOf(u.Scheme+"://"+strings.ToLower(u.Host)+u.EscapedPath()))
}

// fetch serves a plain HTTP request: from the cache when it is a package
// file already held, otherwise from the origin, keeping a copy if it is one.
func (g *Gateway) fetch(w http.ResponseWriter, r *http.Request) {
	g.serve(w, r, r.URL, g.upstream)
}

// mirror serves a request for "/mirror/<host>/<path>" by fetching
// "https://<host>/<path>" itself. A machine whose repository is given to it
// as an address on the gateway gets its package files from the cache even
// though the repository is only reachable over HTTPS, which a proxy can
// carry but cannot read. The machine still checks every package against
// the repository's signed index, so the gateway is not trusted for what
// the packages contain.
func (g *Gateway) mirror(w http.ResponseWriter, r *http.Request) {
	host, path, _ := strings.Cut(strings.TrimPrefix(r.URL.EscapedPath(), "/mirror/"), "/")
	if r.Method != http.MethodGet && r.Method != http.MethodHead || host == "" || strings.ContainsAny(host, "@:") {
		http.Error(w, "a mirror address is /mirror/<host>/<path>, and can only be read", http.StatusBadRequest)
		return
	}
	target, err := url.Parse("https://" + host + "/" + path)
	if err != nil {
		http.Error(w, "that is not an address", http.StatusBadRequest)
		return
	}
	target.RawQuery = r.URL.RawQuery
	r.Body = http.NoBody
	g.serve(w, r, target, g.following)
}

// serve answers a request from the cache when it is for a package file
// already held, otherwise from the origin, keeping a copy if it is one.
// A request that carries a login is never kept: what it fetches may not
// be for everyone.
func (g *Gateway) serve(w http.ResponseWriter, r *http.Request, target *url.URL, client *http.Client) {
	keep := r.Method == http.MethodGet && packageFile(target.Path) && r.Header.Get("Range") == "" && target.RawQuery == "" && r.Header.Get("Authorization") == ""
	file := g.entry(target)
	if keep {
		if f, err := os.Open(file); err == nil {
			defer f.Close()
			if st, err := f.Stat(); err == nil {
				now := time.Now()
				os.Chtimes(file, now, now) // most recently used
				g.hits.Add(1)
				logs.Mark(w, "served from the cache")
				g.saved.Add(st.Size())
				w.Header().Set("X-Cache", "HIT")
				w.Header().Set("Content-Type", "application/octet-stream")
				http.ServeContent(w, r, "", st.ModTime(), f)
				return
			}
		}
	}
	out, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), r.Body)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	for k, v := range r.Header {
		if !strings.HasPrefix(k, "Proxy-") && k != "Connection" {
			out.Header[k] = v
		}
	}
	resp, err := client.Do(out)
	if err != nil {
		if errors.Is(err, errRefused) {
			g.denied.Add(1)
			logs.Mark(w, "refused: the destination is private or not on the list")
			http.Error(w, errRefused.Error(), http.StatusForbidden)
			return
		}
		logs.Mark(w, "unreachable: "+err.Error())
		http.Error(w, "the origin could not be reached: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for k, v := range resp.Header {
		w.Header()[k] = v
	}
	body := io.Reader(resp.Body)
	var tmp *os.File
	var kept *spare
	if keep && resp.StatusCode == http.StatusOK {
		g.misses.Add(1)
		logs.Mark(w, "fetched and kept")
		w.Header().Set("X-Cache", "MISS")
		if tmp, err = os.CreateTemp(g.cache, "incoming-*"); err == nil {
			// Through a spare: a copy that cannot be written, on a full
			// disk for one, must not stop the client's.
			kept = &spare{w: tmp}
			body = io.TeeReader(resp.Body, kept)
		}
	} else {
		g.passed.Add(1)
		logs.Mark(w, "passed through")
		w.Header().Set("X-Cache", "PASS")
	}
	w.WriteHeader(resp.StatusCode)
	n, err := io.Copy(w, body)
	if tmp == nil {
		return
	}
	tmp.Close()
	// Keep only a copy known to be whole.
	if err == nil && kept.err == nil && (resp.ContentLength < 0 || n == resp.ContentLength) && os.Rename(tmp.Name(), file) == nil {
		g.trim()
		return
	}
	os.Remove(tmp.Name())
	if kept.err != nil {
		logs.Logf("warn", "A file was delivered and could not be kept for the next request", "why", kept.err.Error())
	}
}

// trim removes the least recently used files until the cache fits its limit.
func (g *Gateway) trim() {
	g.mu.Lock()
	defer g.mu.Unlock()
	entries, _ := os.ReadDir(g.cache)
	type held struct {
		path string
		size int64
		used time.Time
	}
	var files []held
	var total int64
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && !strings.HasPrefix(e.Name(), "incoming-") {
			files = append(files, held{filepath.Join(g.cache, e.Name()), info.Size(), info.ModTime()})
			total += info.Size()
		}
	}
	sort.Slice(files, func(a, b int) bool { return files[a].used.Before(files[b].used) })
	for _, f := range files {
		if total <= g.limit {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}

func (g *Gateway) status(w http.ResponseWriter) {
	entries, _ := os.ReadDir(g.cache)
	var size int64
	n := 0
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			size += info.Size()
			n++
		}
	}
	w.Header().Set("Content-Type", "application/json")
	out := map[string]any{
		"version": version.Version, "served_from_cache": g.hits.Load(), "fetched_and_kept": g.misses.Load(),
		"passed_through": g.passed.Load(), "tunnels": g.tunnels.Load(), "refused": g.denied.Load(),
		"bytes_saved": g.saved.Load(), "cache_files": n, "cache_bytes": size, "cache_limit_bytes": g.limit,
	}
	g.registryStatus(out)
	json.NewEncoder(w).Encode(out)
}

func parseNets(list string) ([]*net.IPNet, error) {
	var out []*net.IPNet
	for _, s := range strings.Split(list, ",") {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		_, n, err := net.ParseCIDR(s)
		if err != nil {
			return nil, fmt.Errorf("%q is not a network such as 192.0.2.0/24", s)
		}
		out = append(out, n)
	}
	return out, nil
}

// gatewayFrom is the address of the machine using the gateway.
func gatewayFrom(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// gatewayRoutine says how loudly to log a request that went well: every
// download and tunnel gets a line, a look at the status page does not.
func gatewayRoutine(r *http.Request) string {
	if r.URL.Host == "" && r.URL.Path == "/status" {
		return "debug"
	}
	return "info"
}

// Command runs the gateway.
func Command() {
	listen := flag.String("listen", environ.Get("LISTEN", "127.0.0.1:8481"), "address to listen on")
	cache := flag.String("cache", environ.Get("CACHE", "./patchbreech-cache"), "directory for kept package files")
	sizeGB := flag.Int("cache-size", environ.Int("CACHE_SIZE", 20), "most the cache may hold, in gigabytes")
	clients := flag.String("clients", environ.Get("CLIENTS", "127.0.0.0/8,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16"), "networks whose machines may use the gateway")
	allow := flag.String("allow", environ.Get("ALLOW", ""), "destination domains to allow, separated by commas; empty allows any public destination")
	portal := flag.String("portal", environ.Get("PORTAL", ""), "address of the portal, which is always allowed even on a private address")
	registries := flag.String("registries", environ.Get("REGISTRIES", defaultRegistries), "container registries to mirror, separated by commas; none turns the registry mirror off")
	logReady, serverReady := logs.Flags("gateway"), logs.ServerFlags()
	flag.Parse()
	logReady(filepath.Join(*cache, "logs"))
	serverReady()
	defer logs.SentOn(5 * time.Second)

	g := &Gateway{cache: *cache, limit: int64(*sizeGB) << 30}
	var err error
	if g.clients, err = parseNets(*clients); err != nil {
		logs.Logf("fatal", err.Error())
		os.Exit(1)
	}
	if g.reg.names, err = parseRegistries(*registries); err != nil {
		logs.Logf("fatal", err.Error())
		os.Exit(1)
	}
	for _, d := range strings.Split(*allow, ",") {
		if d = strings.ToLower(strings.TrimSpace(d)); d != "" {
			g.allow = append(g.allow, d)
		}
	}
	if *portal != "" {
		u, err := url.Parse(*portal)
		if err != nil || u.Hostname() == "" {
			logs.Logf("fatal", "The portal address is not valid")
			os.Exit(1)
		}
		port := u.Port()
		if port == "" {
			port = "443"
			if u.Scheme == "http" {
				port = "80"
			}
		}
		g.portal = net.JoinHostPort(strings.ToLower(u.Hostname()), port)
	}
	if err := os.MkdirAll(g.cache, 0o700); err != nil {
		logs.Logf("fatal", "Cannot use the cache directory: "+err.Error())
		os.Exit(1)
	}
	g.upstream = &http.Client{
		Transport: &http.Transport{DialContext: g.dial, Proxy: nil, ResponseHeaderTimeout: 60 * time.Second},
		// A redirect is handed back to the client, which asks again through
		// the gateway, so every hop is checked.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	g.following = &http.Client{
		Transport: g.upstream.Transport,
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) >= 5 || next.URL.Scheme != "https" {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}

	srv := &http.Server{Addr: *listen, Handler: logs.AccessLog(g, gatewayFrom, gatewayRoutine), ReadHeaderTimeout: 10 * time.Second, ErrorLog: logs.ServerLog("gateway")}
	ctx, stop := hostos.UntilStopped()
	defer stop()
	go func() {
		<-ctx.Done()
		srv.Close()
	}()
	logs.Logf("info", fmt.Sprintf("patchbreech %s gateway listening on %s, keeping up to %d GB in %s", version.Version, *listen, *sizeGB, g.cache))
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logs.Logf("fatal", err.Error())
		os.Exit(1)
	}
}
