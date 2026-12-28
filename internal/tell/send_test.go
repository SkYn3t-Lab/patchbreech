// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package tell

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

type heard struct {
	method, host, path, query, body string
	header                          http.Header
}

type ears struct {
	sync.Mutex
	got    []heard
	status []int // answered in turn, then 200
}

// listen stands for every service: the fixed hosts are reached over a
// transport that brings their calls here.
func listen(t *testing.T) (*ears, string) {
	e := &ears{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		e.Lock()
		defer e.Unlock()
		e.got = append(e.got, heard{r.Method, r.Host, r.URL.Path, r.URL.RawQuery, string(b), r.Header.Clone()})
		if len(e.status) > 0 {
			w.WriteHeader(e.status[0])
			e.status = e.status[1:]
		}
		if r.URL.Path == "/api/chat.postMessage" {
			io.WriteString(w, `{"ok":true}`)
		} else if strings.HasPrefix(r.URL.Path, "/_matrix") {
			io.WriteString(w, `{"access_token":"T","room_id":"!r:example.com","joined_rooms":["!j:example.com"]}`)
		}
	}))
	was, wait := http.DefaultTransport, pauses
	at := strings.TrimPrefix(s.URL, "http://")
	http.DefaultTransport = &http.Transport{DialTLSContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, at)
	}}
	pauses = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { s.Close(); http.DefaultTransport, pauses = was, wait })
	return e, at
}

func give(t *testing.T, address string) error {
	t.Helper()
	s, err := parseAddress(address)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return s.send(context.Background(), message{title: "Title", body: "line one\nline <two>", level: "error"})
}

func TestEachServiceIsSentWhatItsDocumentationSays(t *testing.T) {
	e, at := listen(t)
	for _, c := range []struct {
		address string
		host    string
		path    string
		holds   []string
		header  [2]string
	}{
		{"discord://tok-en@123?thread_id=9", "discord.com", "/api/v10/webhooks/123/tok-en", []string{`"content":"Title\nline one`, `"parse":[]`}, [2]string{}},
		{"slack://hook:AAA-BBB-CCC@webhook?botname=pb", "hooks.slack.com", "/services/AAA/BBB/CCC", []string{`"username":"pb"`, `*Title*`, `\u0026lt;two`}, [2]string{}},
		{"slack://watchtower@AAA/BBB/CCC", "hooks.slack.com", "/services/AAA/BBB/CCC", []string{`"username":"watchtower"`}, [2]string{}},
		{"slack://xoxb:1-2-abc@C001", "slack.com", "/api/chat.postMessage", []string{`"channel":"C001"`}, [2]string{"Authorization", "Bearer xoxb-1-2-abc"}},
		{"teams://?host=" + url.QueryEscape("https://prod.example.com/workflows/a?sig=s"), "prod.example.com", "/workflows/a", []string{"AdaptiveCard", `"text":"Title"`, `"text":"line one"`}, [2]string{}},
		{"telegram://110:AAH@telegram?chats=@chan,-100:5&preview=no", "api.telegram.org", "/bot110:AAH/sendMessage", []string{`"message_thread_id":5`, `"is_disabled":true`, `"chat_id":"-100"`}, [2]string{}},
		{"pushover://shoutrrr:apit@userk/?devices=a,b", "api.pushover.net", "/1/messages.json", []string{"token=apit", "user=userk", "device=a%2Cb", "priority=1", "title=Title"}, [2]string{}},
		{"ntfy://:tk@" + at + "/base/topic1?disabletls=yes&tags=a,b", at, "/base/", []string{`"topic":"topic1"`, `"priority":5`, `"tags":["a","b"]`}, [2]string{"Authorization", "Basic OnRr"}},
		{"gotify://" + at + "/sub/Atoken?disabletls=yes", at, "/sub/message", []string{`"priority":8`, `"title":"Title"`}, [2]string{"X-Gotify-Key", "Atoken"}},
		{"signal://" + at + "/+100/+200?disabletls=yes&token=bt", at, "/v2/send", []string{`"number":"+100"`, `"recipients":["+200"]`}, [2]string{"Authorization", "Bearer bt"}},
		{"generic://" + at + "/hook?disabletls=yes&template=json&$source=pb&@acceptLanguage=en&other=1", at, "/hook", []string{`"message":"line one`, `"source":"pb"`, `"title":"Title"`}, [2]string{"Accept-Language", "en"}},
		{"generic+http://" + at + "/plain", at, "/plain", []string{"line one\nline <two>"}, [2]string{"Content-Type", "text/plain; charset=utf-8"}},
		{"matrix://bot:pw@" + at + "/?disabletls=yes&rooms=general", at, "/_matrix/client/v3/login", []string{`"password":"pw"`}, [2]string{}},
	} {
		e.got = nil
		if err := give(t, c.address); err != nil {
			t.Errorf("%s: %v", c.address, err)
			continue
		}
		if len(e.got) == 0 {
			t.Errorf("%s: nothing arrived", c.address)
			continue
		}
		h := e.got[0]
		if c.path == "/bot110:AAH/sendMessage" {
			h = e.got[len(e.got)-1]
		}
		if h.host != c.host || h.path != c.path {
			t.Errorf("%s: arrived at %s%s", c.address, h.host, h.path)
		}
		for _, want := range c.holds {
			if !strings.Contains(h.body, want) {
				t.Errorf("%s: %q is not in %s", c.address, want, h.body)
			}
		}
		if c.header[0] != "" && h.header.Get(c.header[0]) != c.header[1] {
			t.Errorf("%s: header %s is %q", c.address, c.header[0], h.header.Get(c.header[0]))
		}
	}
}

func TestMatrixJoinsSendsAndSignsOut(t *testing.T) {
	e, at := listen(t)
	if err := give(t, "matrix://bot:pw@"+at+"/?disabletls=yes&rooms=general"); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, h := range e.got {
		paths = append(paths, h.method+" "+h.path)
	}
	all := strings.Join(paths, "\n")
	for _, want := range []string{"POST /_matrix/client/v3/join/#general", "PUT /_matrix/client/v3/rooms/!r:example.com/send/m.room.message/", "POST /_matrix/client/v3/logout"} {
		if !strings.Contains(all, want) {
			t.Errorf("%q is not among:\n%s", want, all)
		}
	}
}

func TestABusyServiceIsTriedThreeTimesAndARefusalOnce(t *testing.T) {
	e, at := listen(t)
	for _, c := range []struct {
		status []int
		calls  int
		fails  bool
	}{
		{[]int{503, 429}, 3, false},
		{[]int{500, 500, 500, 500}, 3, true},
		{[]int{404}, 1, true},
		{[]int{302}, 1, true},
	} {
		e.got, e.status = nil, c.status
		err := give(t, "generic://"+at+"/secretpath?disabletls=yes")
		if len(e.got) != c.calls || (err != nil) != c.fails {
			t.Errorf("%v: %d calls, %v", c.status, len(e.got), err)
		}
		if err != nil && strings.Contains(err.Error(), "secretpath") {
			t.Errorf("the address is in %q", err)
		}
	}
}

func TestNoErrorHoldsTheAddress(t *testing.T) {
	logs.Reset()
	for _, address := range []string{
		"discord://SECRET@notanumber", "slack://SECRET@x", "teams://?host=http://SECRET", "telegram://SECRET@telegram",
		"smtp://u:SECRET@mail.example.com/?toaddresses=a@example.com", "mqtt://:SECRET@host/t", "pushover://shoutrrr:SECRET@u/?encryptionkey=SECRET",
		"nosuch://SECRET@x", "SECRET", "gotify://host/", "script://SECRET/x", "discord://SECRET@1 2",
	} {
		_, err := parseAddress(address)
		if err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: %v", address, err)
		}
	}
	old := pauses
	pauses = []time.Duration{0, 0}
	defer func() { pauses = old }()
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	at := l.Addr().String()
	l.Close()
	for _, address := range []string{"gotify://" + at + "/SECRET?disabletls=yes", "mqtt://u:SECRET@" + at + "/t", "smtp://" + at + "/?fromaddress=a@example.com&toaddresses=b@example.com"} {
		if err := give(t, address); err == nil || strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), at) {
			t.Errorf("%s: %v", address, err)
		}
	}
}

// serve answers one connection at a time with talk.
func serve(t *testing.T, talk func(net.Conn)) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			talk(c)
			c.Close()
		}
	}()
	return l.Addr().String()
}

func TestMailIsHandedOver(t *testing.T) {
	got := make(chan string, 1)
	at := serve(t, func(c net.Conn) {
		r := bufio.NewReader(c)
		io.WriteString(c, "220 hi\r\n")
		var all strings.Builder
		data := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			all.WriteString(line)
			switch {
			case data && line == ".\r\n":
				data = false
				io.WriteString(c, "250 ok\r\n")
			case data:
			case strings.HasPrefix(line, "EHLO"):
				io.WriteString(c, "250-x\r\n250 AUTH LOGIN\r\n")
			case strings.HasPrefix(line, "AUTH"):
				io.WriteString(c, "334 VXNlcm5hbWU6\r\n")
				r.ReadString('\n')
				io.WriteString(c, "334 UGFzc3dvcmQ6\r\n")
				r.ReadString('\n')
				io.WriteString(c, "235 ok\r\n")
			case strings.HasPrefix(line, "DATA"):
				data = true
				io.WriteString(c, "354 go\r\n")
			case strings.HasPrefix(line, "QUIT"):
				io.WriteString(c, "221 bye\r\n")
				got <- all.String()
				return
			default:
				io.WriteString(c, "250 ok\r\n")
			}
		}
	})
	if err := give(t, "smtp://u:p@"+at+"/?fromaddress=a+x@example.com&toaddresses=b@example.com,c@example.com"); err != nil {
		t.Fatal(err)
	}
	said := <-got
	for _, want := range []string{"MAIL FROM:<a+x@example.com>", "RCPT TO:<c@example.com>", "Subject: Title", "line <two>"} {
		if !strings.Contains(said, want) {
			t.Errorf("%q is not in:\n%s", want, said)
		}
	}
}

func TestMQTTPublishesAtEachQuality(t *testing.T) {
	for qos, want := range map[string][]byte{"0": {0x30}, "1": {0x32}, "2": {0x34, 0x62}} {
		got := make(chan []byte, 1)
		at := serve(t, func(c net.Conn) {
			r := bufio.NewReader(c)
			var kinds []byte
			for {
				kind, body, err := mqttRead(r)
				if err != nil || kind == 0xe0 {
					got <- kinds
					return
				}
				switch kind & 0xf0 {
				case 0x10:
					c.Write([]byte{0x20, 2, 0, 0})
					continue
				case 0x30:
					if !strings.HasPrefix(string(body), "\x00\x03a/b") {
						t.Errorf("topic: %q", body)
					}
					if kind&6 == 2 {
						c.Write([]byte{0x40, 2, 0, 1})
					} else if kind&6 == 4 {
						c.Write([]byte{0x50, 2, 0, 1})
					}
				case 0x60:
					c.Write([]byte{0x70, 2, 0, 1})
				}
				kinds = append(kinds, kind)
			}
		})
		if err := give(t, "mqtt://u:p@"+at+"/a/b?qos="+qos); err != nil {
			t.Fatalf("qos %s: %v", qos, err)
		}
		if kinds := <-got; string(kinds) != string(want) {
			t.Errorf("qos %s: %x", qos, kinds)
		}
	}
}

func TestAScriptGetsTheMessage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script")
	}
	dir := t.TempDir()
	path, out := filepath.Join(dir, "s.sh"), filepath.Join(dir, "out")
	os.WriteFile(path, []byte("#!/bin/sh\n{ echo \"$PATCHBREECH_NOTIFY_TITLE\"; cat; } >"+out+"\n"), 0o700)
	if err := give(t, "script://"+path); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if string(b) != "Title\nline one\nline <two>\n" {
		t.Errorf("%q", b)
	}
}
