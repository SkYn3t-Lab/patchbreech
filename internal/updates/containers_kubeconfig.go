// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// How the Kubernetes API is reached: with a kubeconfig file, or from inside
// the cluster with the pod's service account.

// KubeOptions is which cluster is looked after and how.
type KubeOptions struct {
	Config     string // a kubeconfig file; empty is the pod's service account
	Context    string // the context of that file; empty is its current one
	Namespaces []string
	Update     bool // workloads that ask for it are changed
	Insecure   bool // take a kubeconfig that says not to check the certificate
}

// serviceAccount is where a pod finds its account (Kubernetes, "Accessing
// the Kubernetes API from a Pod"). A variable so that tests can move it.
var serviceAccount = "/var/run/secrets/kubernetes.io/serviceaccount"

const kubeconfigMost = 1 << 20

func inCluster() (*Kube, error) {
	host, port := os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT_HTTPS")
	if host == "" || port == "" {
		return nil, errors.New("--kubernetes is for a patchbreech that runs as a pod in the cluster, and this one does not; give a kubeconfig file with --kubeconfig")
	}
	ca, err := os.ReadFile(filepath.Join(serviceAccount, "ca.crt"))
	if err != nil {
		return nil, fmt.Errorf("the certificate of the cluster cannot be read from the pod's service account: %w", err)
	}
	cfg := &tls.Config{RootCAs: x509.NewCertPool(), MinVersion: tls.VersionTLS12}
	if !cfg.RootCAs.AppendCertsFromPEM(ca) {
		return nil, errors.New("the pod's service account holds no certificate of the cluster")
	}
	token := filepath.Join(serviceAccount, "token")
	if _, err := os.Stat(token); err != nil {
		return nil, fmt.Errorf("the pod has no token of a service account (automountServiceAccountToken): %w", err)
	}
	return &Kube{server: "https://" + net.JoinHostPort(host, port), tokenFile: token, hc: kubeHTTP(cfg)}, nil
}

func kubeHTTP(cfg *tls.Config) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = cfg
	// The token is for this server and is never carried to another.
	return &http.Client{Timeout: time.Minute, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// kubeconfig is the part of the file that is used (Kubernetes, "kubeconfig
// (v1)").
type kubeconfig struct {
	CurrentContext string `json:"current-context"`
	Clusters       []struct {
		Name    string
		Cluster map[string]any
	}
	Contexts []struct {
		Name    string
		Context struct{ Cluster, User string }
	}
	Users []struct {
		Name string
		User map[string]any
	}
}

func fromKubeconfig(o KubeOptions) (*Kube, error) {
	f, err := os.Open(o.Config)
	if err != nil {
		return nil, fmt.Errorf("the kubeconfig file cannot be read: %w", err)
	}
	defer f.Close()
	text, err := io.ReadAll(io.LimitReader(f, kubeconfigMost+1))
	if err != nil || len(text) > kubeconfigMost {
		return nil, fmt.Errorf("%s cannot be read, or is larger than a kubeconfig file may be", o.Config)
	}
	var c kubeconfig
	if trimmed := strings.TrimSpace(string(text)); !strings.HasPrefix(trimmed, "{") {
		tree, err := readYAML(string(text))
		if err != nil {
			return nil, fmt.Errorf("%s is not understood: %w; \"kubectl config view --raw --flatten -o json\" writes it in a form that is", o.Config, err)
		}
		if text, err = json.Marshal(tree); err != nil {
			return nil, err
		}
	}
	if err := json.Unmarshal(text, &c); err != nil {
		return nil, fmt.Errorf("%s is not a kubeconfig file: %w", o.Config, err)
	}
	want := o.Context
	if want == "" {
		want = c.CurrentContext
	}
	var clusterName, userName string
	found := false
	for _, x := range c.Contexts {
		if x.Name == want {
			clusterName, userName, found = x.Context.Cluster, x.Context.User, true
		}
	}
	if !found {
		return nil, fmt.Errorf("%s has no context named %q; name one with --kube-context", o.Config, want)
	}
	var cluster, account map[string]any
	for _, x := range c.Clusters {
		if x.Name == clusterName {
			cluster = x.Cluster
		}
	}
	for _, x := range c.Users {
		if x.Name == userName {
			account = x.User
		}
	}
	if cluster == nil || account == nil {
		return nil, fmt.Errorf("%s does not say what the cluster and the user of the context %q are", o.Config, want)
	}
	text1 := func(m map[string]any, key string) string { v, _ := m[key].(string); return v }
	// Relative paths are from the folder of the file.
	at := func(path string) string {
		if filepath.IsAbs(path) {
			return path
		}
		return filepath.Join(filepath.Dir(o.Config), path)
	}
	// data is a certificate or key, written into the file or named by it.
	data := func(m map[string]any, key string) ([]byte, error) {
		if v := text1(m, key+"-data"); v != "" {
			b, err := base64.StdEncoding.DecodeString(v)
			if err != nil {
				return nil, fmt.Errorf("%s-data in %s is not base64", key, o.Config)
			}
			return b, nil
		}
		if v := text1(m, key); v != "" {
			return os.ReadFile(at(v))
		}
		return nil, nil
	}
	if account["exec"] != nil || account["auth-provider"] != nil {
		return nil, fmt.Errorf("the user %q of %s signs in by running a program (exec or auth-provider), and patchbreech does not run a program that a file names; give it a kubeconfig with the token of a service account or with a client certificate", userName, o.Config)
	}
	server, err := url.Parse(text1(cluster, "server"))
	if err != nil || server.Scheme != "https" || server.Host == "" || server.User != nil {
		return nil, fmt.Errorf("the server of the cluster %q has to be an https:// address", clusterName)
	}
	if text1(cluster, "proxy-url") != "" {
		return nil, errors.New("proxy-url in a kubeconfig file is not supported; set HTTPS_PROXY instead")
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: text1(cluster, "tls-server-name")}
	if skip, _ := strconv.ParseBool(fmt.Sprint(cluster["insecure-skip-tls-verify"])); skip {
		if !o.Insecure {
			return nil, fmt.Errorf("%s says not to check the cluster's certificate, so whoever is in between could take over the cluster; give its certificate authority, or say --insecure-engine", o.Config)
		}
		cfg.InsecureSkipVerify = true
	}
	ca, err := data(cluster, "certificate-authority")
	if err != nil {
		return nil, fmt.Errorf("the certificate authority of the cluster: %w", err)
	}
	if ca != nil {
		cfg.RootCAs = x509.NewCertPool()
		if !cfg.RootCAs.AppendCertsFromPEM(ca) {
			return nil, errors.New("the certificate authority of the cluster holds no certificate in PEM form")
		}
	}
	cert, err := data(account, "client-certificate")
	if err == nil {
		var key []byte
		if key, err = data(account, "client-key"); err == nil && cert != nil {
			var pair tls.Certificate
			if pair, err = tls.X509KeyPair(cert, key); err == nil {
				cfg.Certificates = []tls.Certificate{pair}
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("the client certificate and key of the user %q cannot be used: %w", userName, err)
	}
	k := &Kube{server: strings.TrimSuffix(server.String(), "/"), token: text1(account, "token"), hc: kubeHTTP(cfg)}
	if file := text1(account, "tokenFile"); file != "" && k.token == "" {
		k.tokenFile = at(file)
	}
	if k.token == "" && k.tokenFile == "" && cfg.Certificates == nil {
		return nil, fmt.Errorf("the user %q of %s has neither a token nor a client certificate", userName, o.Config)
	}
	return k, nil
}

// readYAML reads the part of YAML that a kubeconfig file is written in: maps
// and lists laid out by their indentation, with plain or quoted values. What
// goes beyond that is refused.
func readYAML(text string) (any, error) {
	var lines []yamlLine
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(raw, " \r")
		body := strings.TrimLeft(line, " ")
		if body == "" || body[0] == '#' || body == "---" {
			continue
		}
		indent := len(line) - len(body)
		// A list's mark is a level of its own.
		for body == "-" || strings.HasPrefix(body, "- ") {
			lines = append(lines, yamlLine{indent, "-"})
			rest := strings.TrimLeft(body[1:], " ")
			indent, body = indent+len(body)-len(rest), rest
		}
		if body != "" {
			lines = append(lines, yamlLine{indent, body})
		}
	}
	if len(lines) == 0 {
		return nil, errors.New("it is empty")
	}
	v, rest, err := yamlBlock(lines, 0)
	if err == nil && len(rest) > 0 {
		err = fmt.Errorf("the line %q is not where it can be", rest[0].body)
	}
	return v, err
}

type yamlLine struct {
	indent int
	body   string
}

func yamlBlock(lines []yamlLine, depth int) (any, []yamlLine, error) {
	if depth > 20 {
		return nil, nil, errors.New("it is nested too deeply")
	}
	first := lines[0]
	if first.body == "-" {
		list := []any{}
		for len(lines) > 0 && lines[0].indent == first.indent && lines[0].body == "-" {
			lines = lines[1:]
			var item any
			if len(lines) > 0 && lines[0].indent > first.indent {
				var err error
				if item, lines, err = yamlBlock(lines, depth+1); err != nil {
					return nil, nil, err
				}
			}
			list = append(list, item)
		}
		return list, lines, nil
	}
	if _, _, ok := kubeKey(first.body); !ok {
		v, err := yamlScalar(first.body)
		return v, lines[1:], err
	}
	m := map[string]any{}
	for len(lines) > 0 && lines[0].indent == first.indent {
		key, value, ok := kubeKey(lines[0].body)
		if !ok {
			break
		}
		lines = lines[1:]
		var v any
		var err error
		switch {
		case value != "":
			v, err = yamlScalar(value)
		// A list may stand as far in as the key it belongs to.
		case len(lines) > 0 && (lines[0].indent > first.indent || lines[0].indent == first.indent && lines[0].body == "-"):
			v, lines, err = yamlBlock(lines, depth+1)
		}
		if err != nil {
			return nil, nil, err
		}
		m[key] = v
	}
	return m, lines, nil
}

func kubeKey(body string) (key, value string, ok bool) {
	if strings.HasSuffix(body, ":") && !strings.Contains(body, ": ") {
		return strings.TrimSuffix(body, ":"), "", true
	}
	key, value, ok = strings.Cut(body, ": ")
	return key, strings.TrimSpace(value), ok
}

func yamlScalar(v string) (any, error) {
	switch {
	case v == "{}":
		return map[string]any{}, nil
	case v == "[]":
		return []any{}, nil
	case v == "null" || v == "~":
		return nil, nil
	case strings.HasPrefix(v, `"`):
		return strconv.Unquote(v)
	case len(v) > 1 && v[0] == '\'' && v[len(v)-1] == '\'':
		return strings.ReplaceAll(v[1:len(v)-1], "''", "'"), nil
	case strings.ContainsRune("{[|>&*!", rune(v[0])):
		return nil, fmt.Errorf("the value beginning %q is written in a part of YAML that is not read", v[:1])
	}
	plain, _, _ := strings.Cut(v, " #")
	return plain, nil
}
