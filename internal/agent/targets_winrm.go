// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Windows without an agent, over Windows Remote Management: the text shell
// of MS-WSMV (Create, Command, Send, Receive, Signal, Delete), over HTTPS
// only. A sign-in is Basic, for a local account where the machine allows it,
// or a client certificate (Microsoft, "Authentication for remote
// connections"). NTLM and Kerberos, which "Negotiate" stands for, are not
// spoken here. The server's certificate is always checked.

const (
	wsmanShell   = "http://schemas.microsoft.com/wbem/wsman/1/windows/shell/"
	wsmanCMD     = wsmanShell + "cmd"
	wsmanMutual  = "http://schemas.dmtf.org/wbem/wsman/1/wsman/secprofile/https/mutual"
	winrmMost    = 8 << 20
	winrmTimeout = 20 * time.Minute
	// A command that has printed nothing within the operation timeout is
	// answered with this fault, and is asked again (MS-WSMV, Receive).
	winrmStillRunning = "2150858793"
)

// bootstrap reads the script from standard input, so that no script is too
// long for a command line.
const winrmBootstrap = `$s=[Console]::In.ReadToEnd(); & ([ScriptBlock]::Create($s))`

type winRM struct {
	name     string
	url      string
	user     string
	password string
	client   *http.Client
	mutual   bool
}

// FarWindows marks this as a connection to a Windows machine.
func (*winRM) FarWindows() {}

func newWinRM(t Target) (*winRM, error) {
	address := t.WinRM
	if _, _, err := net.SplitHostPort(address); err != nil {
		port := t.Port
		if port == 0 {
			port = 5986
		}
		address = net.JoinHostPort(strings.Trim(address, "[]"), fmt.Sprint(port))
	}
	tlsc := &tls.Config{MinVersion: tls.VersionTLS12}
	if t.CA != "" {
		pem, err := os.ReadFile(t.CA)
		if err != nil {
			return nil, fmt.Errorf("the certificate file %s named by \"ca\" cannot be read: %w", t.CA, err)
		}
		tlsc.RootCAs = x509.NewCertPool()
		if !tlsc.RootCAs.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("the file %s named by \"ca\" holds no certificate in PEM form", t.CA)
		}
	}
	w := &winRM{name: t.Name, url: "https://" + address + "/wsman", user: t.User}
	if t.Cert != "" {
		pair, err := tls.LoadX509KeyPair(t.Cert, t.Key)
		if err != nil {
			return nil, fmt.Errorf("the client certificate (\"cert\") and its key (\"key\") cannot be read: %w", err)
		}
		tlsc.Certificates, w.mutual = []tls.Certificate{pair}, true
	} else {
		var err error
		if w.password, err = secretFile("the password of "+t.Name, t.PasswordFile); err != nil {
			return nil, err
		}
	}
	// No proxy: a sign-in goes straight to the machine it is for.
	w.client = &http.Client{Timeout: 90 * time.Second, Transport: &http.Transport{TLSClientConfig: tlsc, Proxy: nil, TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirected") }}
	return w, nil
}

func uuid() string {
	var b [16]byte
	rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return strings.ToUpper(fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:]))
}

func escape(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// envelope is one request, in the form MS-WSMV's examples have.
func (w *winRM) envelope(action, shell, options, body string) string {
	selector := ""
	if shell != "" {
		selector = `<w:SelectorSet><w:Selector Name="ShellId">` + escape(shell) + `</w:Selector></w:SelectorSet>`
	}
	return `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:a="http://schemas.xmlsoap.org/ws/2004/08/addressing" xmlns:w="http://schemas.dmtf.org/wbem/wsman/1/wsman.xsd" xmlns:rsp="http://schemas.microsoft.com/wbem/wsman/1/windows/shell"><s:Header>` +
		`<a:To>` + escape(w.url) + `</a:To><a:ReplyTo><a:Address s:mustUnderstand="true">http://schemas.xmlsoap.org/ws/2004/08/addressing/role/anonymous</a:Address></a:ReplyTo>` +
		`<a:Action s:mustUnderstand="true">` + action + `</a:Action><a:MessageID>uuid:` + uuid() + `</a:MessageID>` +
		`<w:ResourceURI s:mustUnderstand="true">` + wsmanCMD + `</w:ResourceURI><w:MaxEnvelopeSize s:mustUnderstand="true">153600</w:MaxEnvelopeSize>` +
		`<w:OperationTimeout>PT60.000S</w:OperationTimeout>` + selector + options + `</s:Header><s:Body>` + body + `</s:Body></s:Envelope>`
}

type wsmanReply struct {
	Body struct {
		Created struct {
			Selectors []string `xml:"ReferenceParameters>SelectorSet>Selector"`
		} `xml:"ResourceCreated"`
		Command struct {
			ID string `xml:"CommandId"`
		} `xml:"CommandResponse"`
		Receive struct {
			Streams []struct {
				Name string `xml:"Name,attr"`
				Data string `xml:",chardata"`
			} `xml:"Stream"`
			State struct {
				State string `xml:"State,attr"`
				Exit  *int   `xml:"ExitCode"`
			} `xml:"CommandState"`
		} `xml:"ReceiveResponse"`
		Fault struct {
			Reason string `xml:"Reason>Text"`
			Detail struct {
				WSMan struct {
					Code string `xml:"Code,attr"`
				} `xml:"WSManFault"`
			} `xml:"Detail"`
		} `xml:"Fault"`
	} `xml:"Body"`
}

var errStillRunning = errors.New("still running")

func (w *winRM) send(ctx context.Context, action, shell, options, body string) (*wsmanReply, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url, strings.NewReader(w.envelope(action, shell, options, body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/soap+xml;charset=UTF-8")
	if w.mutual {
		req.Header.Set("Authorization", wsmanMutual)
	} else {
		req.SetBasicAuth(w.user, w.password)
	}
	resp, err := w.client.Do(req)
	if err != nil {
		var unknown x509.UnknownAuthorityError
		var name x509.HostnameError
		if errors.As(err, &unknown) || errors.As(err, &name) {
			return nil, fmt.Errorf("the certificate of %s was not accepted, so nothing was sent to it (name its issuer's certificate in \"ca\", and use the name the certificate is for): %w", w.name, err)
		}
		return nil, fmt.Errorf("cannot reach %s over WinRM: %w", w.name, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, winrmMost))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, fmt.Errorf("%s did not accept the sign-in. A password sign-in needs a local account and Basic authentication turned on in its WinRM service; a certificate needs certificate authentication and a mapping for it", w.name)
	}
	var r wsmanReply
	if err := xml.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("%s answered with status %d and something that is not a WinRM answer", w.name, resp.StatusCode)
	}
	if r.Body.Fault.Detail.WSMan.Code == winrmStillRunning {
		return nil, errStillRunning
	}
	if r.Body.Fault.Reason != "" || resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s refused the request (status %d): %s", w.name, resp.StatusCode, text.Clip(text.FirstLine(strings.TrimSpace(r.Body.Fault.Reason)), 200))
	}
	return &r, nil
}

// powershell16 is a command line for -EncodedCommand, which takes the
// command as UTF-16 in base64.
func powershell16(script string) string {
	var b []byte
	for _, u := range utf16.Encode([]rune(script)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// farScript turns the call hostos.Powershell makes, with a script in a
// file of this machine, into the script itself with its arguments.
func farScript(name string, args []string) (string, error) {
	for i, a := range args {
		if a != "-File" || i+1 >= len(args) || name != "powershell" {
			continue
		}
		body, err := os.ReadFile(args[i+1])
		if err != nil {
			return "", err
		}
		rest := args[i+2:]
		if len(rest) == 0 {
			return string(body), nil
		}
		call := "& {\n" + string(body) + "\n}"
		for _, r := range rest {
			if strings.HasPrefix(r, "-") {
				call += " " + r
			} else {
				call += " '" + strings.ReplaceAll(r, "'", "''") + "'"
			}
		}
		return call, nil
	}
	return "", fmt.Errorf("only PowerShell scripts run over WinRM, not %s", name)
}

// Run carries out a PowerShell script on the machine.
func (w *winRM) Run(ctx context.Context, name string, args ...string) (string, error) {
	script, err := farScript(name, args)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, winrmTimeout)
	defer cancel()

	r, err := w.send(ctx, "http://schemas.xmlsoap.org/ws/2004/09/transfer/Create", "",
		`<w:OptionSet><w:Option Name="WINRS_NOPROFILE">TRUE</w:Option><w:Option Name="WINRS_CODEPAGE">65001</w:Option></w:OptionSet>`,
		`<rsp:Shell><rsp:InputStreams>stdin</rsp:InputStreams><rsp:OutputStreams>stdout stderr</rsp:OutputStreams></rsp:Shell>`)
	if err != nil {
		return "", err
	}
	if len(r.Body.Created.Selectors) == 0 {
		return "", fmt.Errorf("%s did not open a shell", w.name)
	}
	shell := strings.TrimSpace(r.Body.Created.Selectors[0])
	defer func() {
		done, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		w.send(done, "http://schemas.xmlsoap.org/ws/2004/09/transfer/Delete", shell, "", "")
	}()

	r, err = w.send(ctx, wsmanShell+"Command", shell, "",
		`<rsp:CommandLine><rsp:Command>powershell</rsp:Command><rsp:Arguments>-NoProfile -NonInteractive -EncodedCommand `+powershell16(winrmBootstrap)+`</rsp:Arguments></rsp:CommandLine>`)
	if err != nil {
		return "", err
	}
	command := strings.TrimSpace(r.Body.Command.ID)
	if command == "" {
		return "", fmt.Errorf("%s did not start the command", w.name)
	}
	id := escape(command)
	// The console reads standard input in the code page of the shell, which
	// is UTF-8 here.
	if _, err := w.send(ctx, wsmanShell+"Send", shell, "",
		`<rsp:Send><rsp:Stream Name="stdin" CommandId="`+id+`" End="true">`+base64.StdEncoding.EncodeToString([]byte(script))+`</rsp:Stream></rsp:Send>`); err != nil {
		return "", err
	}

	var out, said bytes.Buffer
	for {
		r, err = w.send(ctx, wsmanShell+"Receive", shell, "", `<rsp:Receive><rsp:DesiredStream CommandId="`+id+`">stdout stderr</rsp:DesiredStream></rsp:Receive>`)
		if errors.Is(err, errStillRunning) {
			continue
		}
		if err != nil {
			return "", err
		}
		for _, s := range r.Body.Receive.Streams {
			b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s.Data))
			if err != nil {
				return "", fmt.Errorf("%s sent output that cannot be read", w.name)
			}
			to := &out
			if s.Name == "stderr" {
				to = &said
			}
			if to.Len()+len(b) > winrmMost {
				return "", fmt.Errorf("%s printed more than %d bytes, which is more than is read", w.name, winrmMost)
			}
			to.Write(b)
		}
		if state := r.Body.Receive.State; strings.HasSuffix(state.State, "/Done") {
			w.send(ctx, wsmanShell+"Signal", shell, "", `<rsp:Signal CommandId="`+id+`"><rsp:Code>`+wsmanShell+`signal/Terminate</rsp:Code></rsp:Signal>`)
			if state.Exit != nil && *state.Exit != 0 {
				return out.String(), fmt.Errorf("the script on %s ended with status %d: %s", w.name, *state.Exit, text.Clip(text.FirstLine(strings.TrimSpace(said.String())), 300))
			}
			return out.String(), nil
		}
	}
}
