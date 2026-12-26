// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package home

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/services"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
	"github.com/SkYn3t-Lab/patchbreech/internal/window"
)

// Port is where the page is unless another is asked for.
const Port = 8495

// Opens says whether the command is "patchbreech home open", which is no
// service: it opens the page in the browser of whoever typed it.
func Opens(args []string) bool { return len(args) > 1 && args[1] == "open" }

// ShowsIcon says whether the command is "patchbreech home icon", which is
// none either: it runs for one account, beside its clock.
func ShowsIcon(args []string) bool { return len(args) > 1 && args[1] == "icon" }

// UninstallsHere says whether the command is "patchbreech home uninstaller",
// which the service starts on a person's screen for a program whose own
// uninstaller asks questions.
func UninstallsHere(args []string) bool { return len(args) > 1 && args[1] == "uninstaller" }

// UninstallerCommand is "patchbreech home uninstaller FILE WORDS".
func UninstallerCommand(args []string) {
	if len(args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: patchbreech home uninstaller FILE WORDS")
		os.Exit(exitWrong)
	}
	os.Exit(updates.RunUninstaller(args[2], args[3]))
}

// readKey reads the key to the page.
func readKey(folder string) ([]byte, error) {
	b, err := os.ReadFile(services.HomeKey(folder))
	if err != nil {
		return nil, err
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(key) < 32 {
		return nil, errors.New("the file with the key does not hold one")
	}
	return key, nil
}

// NoSuchWord is what is said of a word after "patchbreech home" that is no
// command of it.
func NoSuchWord(word string) string {
	return fmt.Sprintf("%q is no command of patchbreech home. Its commands are %s. With none of them it is the service itself.", word, strings.Join(everyWord(), ", "))
}

// Command is "patchbreech home": this computer looked after without a
// portal, with a page of its own.
func Command() {
	folder := flag.String("state", environ.Get("STATE", services.HomeFolder()), "folder for what this computer keeps")
	port := flag.Int("port", environ.Int("PORT", Port), "port of the page, on this computer alone")
	sock := hostos.DockerSocket()
	flag.StringVar(&sock, "host", sock, "path of the Docker engine socket")
	updates.InsideFlag()
	updates.InsideUpdatesFlag()
	logReady := logs.Flags("home")
	flag.Parse()
	// A word that is no command must not start the service a second time.
	if flag.NArg() > 0 {
		fmt.Fprintln(os.Stderr, NoSuchWord(flag.Arg(0)))
		os.Exit(exitWrong)
	}
	logReady(filepath.Join(*folder, "logs"))
	fail := func(msg string) {
		logs.Logf("fatal", msg)
		os.Exit(1)
	}
	key, err := readKey(*folder)
	if err != nil {
		fail("The key to the page cannot be read: " + err.Error() + ". \"patchbreech install home\" makes one.")
	}
	h, err := Open(filepath.Join(*folder, "home.json"), Here(sock, *folder), time.Now)
	if err != nil {
		fail(err.Error())
	}
	ctx, stop := hostos.UntilStopped()
	defer stop()
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(*port)))
	if err != nil {
		fail("The page cannot be served: " + err.Error())
	}
	srv := &http.Server{Handler: NewPage(ctx, h, key, *port).Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() {
		if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
			fail("The page stopped: " + err.Error())
		}
	}()
	logs.Logf("info", "patchbreech "+version.Version+" looks after this computer. Its page opens with \"patchbreech home open\"")
	if b, err := os.ReadFile(services.HomeAccount(*folder)); err == nil {
		if self, err := os.Executable(); err == nil {
			go updates.KeepAtDesk(ctx, strings.TrimSpace(string(b)), self, "home", "icon", "--state", *folder, "--port", strconv.Itoa(*port))
		}
	}
	h.Tick(ctx)
	every := time.NewTicker(time.Minute)
	defer every.Stop()
	for {
		select {
		case <-ctx.Done():
			bye, end := context.WithTimeout(context.Background(), 5*time.Second)
			defer end()
			srv.Shutdown(bye)
			return
		case <-every.C:
			h.Tick(ctx)
		}
	}
}

// OpenCommand is "patchbreech home open".
func OpenCommand() {
	folder := flag.String("state", services.HomeFolder(), "folder the service keeps its things in")
	port := flag.Int("port", Port, "port of the page")
	small := flag.Bool("small", false, "open the small window, beside the clock")
	browser := flag.Bool("browser", false, "open the page in the browser rather than in a window of its own")
	show := flag.Bool("print", false, "print the address instead of opening it; it lets one browser in, once, within a minute")
	flag.Parse()
	address, err := wayIn(*folder, *port)
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		if address == "" {
			os.Exit(1)
		}
	}
	if *show {
		fmt.Println(address)
		return
	}
	if !*browser {
		// What the small window's page asks for: the full window, and itself
		// put away, as a double click on the icon does.
		full := func() {
			self, err := os.Executable()
			if err != nil {
				return
			}
			window.Minimize("small")
			c := exec.Command(self, "home", "open", "--state", *folder, "--port", strconv.Itoa(*port))
			window.Quiet(c)
			c.Start()
		}
		now := stateAt(*port)
		err := inWindow(address, *small, now != nil && !now.SetUp, full)
		if err == nil {
			return
		}
		if runtime.GOOS == "windows" {
			// On Windows patchbreech has a window of its own, and a click on
			// its icon starts no browser: it says what is wrong instead.
			words := "patchbreech could not open its window: " + strings.TrimRight(err.Error(), ".") + "."
			fmt.Fprintln(os.Stderr, words)
			window.Say("patchbreech", words+"\n\nIts window is drawn by the Microsoft Edge WebView2 Runtime, which is part of Windows 11. To see the page in a browser, run: patchbreech home open --browser")
			os.Exit(1)
		}
		if runtime.GOOS == "linux" {
			fmt.Fprintln(os.Stderr, "The page opens in the browser: "+err.Error()+".")
		}
		// The code of an address lets one in once; the window may have used it.
		if again, err := wayIn(*folder, *port); err == nil {
			address = again
		}
	}
	if err := browse(address); err != nil {
		fmt.Fprintln(os.Stderr, "No browser could be opened: "+err.Error()+". Open this address yourself, within a minute: "+address)
		os.Exit(1)
	}
}

// wayIn is an address that lets one browser in. An account that may not read
// the key gets the page to look at, and an error that says so.
func wayIn(folder string, port int) (string, error) {
	name := Name
	if runtime.GOOS == "darwin" {
		name = "127.0.0.1" // Safari does not lead names under localhost here
	}
	base := "http://" + net.JoinHostPort(name, strconv.Itoa(port))
	key, err := readKey(folder)
	if err != nil {
		return base + "/", errors.New("This account may look and not change anything: only the account that installed patchbreech may.")
	}
	r, err := http.NewRequest("POST", "http://127.0.0.1:"+strconv.Itoa(port)+"/api/code", nil)
	if err != nil {
		return "", err
	}
	r.Header.Set("Authorization", "Bearer "+hex.EncodeToString(key))
	// Never through a proxy: the key stays on this computer.
	c := http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: nil}}
	res, err := c.Do(r)
	if err != nil {
		return "", errors.New("patchbreech does not answer on this computer: " + err.Error())
	}
	defer res.Body.Close()
	var got struct{ Code, Error string }
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil || got.Code == "" {
		return "", errors.New("patchbreech did not let this account in. " + got.Error)
	}
	return base + "/in?code=" + got.Code, nil
}

// stateAt is what the service says of this computer, or nothing when it does not
// answer. Never through a proxy.
func stateAt(port int) *State {
	client := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}
	res, err := client.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/api/state")
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var s State
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&s) != nil {
		return nil
	}
	return &s
}

// inWindow shows the page in a window of this program's own until it is
// closed. The first run has a smaller one, which grows when it is done.
func inWindow(address string, small, first bool, full func()) error {
	folder, err := os.UserCacheDir() // on Windows the account's own, not roaming, folder
	if err != nil {
		return err
	}
	folder = filepath.Join(folder, "patchbreech", "window")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	icon, _ := web.ReadFile("web/icon-calm.ico")
	o := window.Options{Name: "home", Title: "patchbreech", Address: address, Folder: folder, Icon: icon, Width: 1280, Height: 860}
	if first {
		o.Grown = [2]int{o.Width, o.Height}
		o.Width, o.Height = 960, 640
	}
	if small {
		o.Name, o.Width, o.Height, o.Corner = "small", 400, 760, true
		o.Said = func(word string) {
			if word == "full" {
				full()
			}
		}
	}
	return window.Open(o)
}

// browse opens an address in the browser of whoever is signed in.
func browse(address string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", address).Start()
	case "darwin":
		return exec.Command("open", address).Start()
	}
	return exec.Command("xdg-open", address).Start()
}
