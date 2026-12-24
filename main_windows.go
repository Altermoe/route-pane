package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"routepane/internal/adapters"
	"routepane/internal/host"
	"routepane/internal/routing"
	"routepane/internal/winroute"
)

// Only package the files served by the host, even in a local development build.
//
//go:embed web/index.html web/assets/app.js web/assets/logo.svg
//go:embed web/assets/style.css web/assets/topology.css web/assets/dialogs.css
var embedded embed.FS

// Start only this executable. The optional draft is a base64url UI hint.
func openAdmin(add string, browser bool) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	path, err := windows.UTF16PtrFromString(self)
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	var flags []string
	if browser {
		flags = append(flags, "-port=0")
	}
	if add != "" {
		flags = append(flags, "-add="+add)
	}
	args, err := windows.UTF16PtrFromString(strings.Join(flags, " "))
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, path, args, nil, windows.SW_SHOWNORMAL)
}

func main() {
	port := flag.Int("port", 0, "browser mode on a loopback HTTP port (0 chooses a free port)")
	noBrowser := flag.Bool("no-browser", false, "browser mode, only print the session URL")
	add := flag.String("add", "", "open the add wizard (new or encoded draft)")
	flag.Parse()
	browser := *noBrowser
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "port" {
			browser = true
		}
	})
	if browser {
		ensureConsole()
	}
	session, fragment, err := newSession(*add, browser)
	if err == nil {
		if browser {
			err = runBrowser(session, fragment, *port, *noBrowser)
		} else {
			err = runDesktop(session, fragment)
		}
	}
	if err != nil {
		if browser {
			fmt.Fprintln(os.Stderr, err)
		} else {
			showStartupError(err)
		}
		os.Exit(1)
	}
}

func showStartupError(err error) {
	title, _ := windows.UTF16PtrFromString("RoutePane")
	message, _ := windows.UTF16PtrFromString("无法启动 RoutePane。\n\n" + err.Error())
	windows.MessageBox(0, message, title, windows.MB_OK|windows.MB_ICONERROR)
}

func newSession(add string, browser bool) (host.Session, string, error) {
	assets, err := fs.Sub(embedded, "web")
	if err != nil {
		return host.Session{}, "", err
	}
	if _, err := fs.Stat(assets, "assets/app.js"); err != nil {
		return host.Session{}, "", errors.New("缺少内嵌界面资源，请使用 build.ps1 重新构建。")
	}
	secret := make([]byte, 32)
	if _, err = rand.Read(secret); err != nil {
		return host.Session{}, "", err
	}
	token := base64.RawURLEncoding.EncodeToString(secret)
	system := adapters.System{}
	elevated := system.IsElevated()
	svc := routing.NewWithBackups(winroute.Table{}, system)
	session := host.Session{Token: token, Assets: assets, Service: svc}
	if !elevated {
		session.OpenAdmin = func(seed string) error { return openAdmin(seed, browser) }
	}
	return session, sessionFragment(token, add, elevated), nil
}

func sessionFragment(token, add string, elevated bool) string {
	if elevated && add != "" {
		if _, err := base64.RawURLEncoding.DecodeString(add); add == "new" || err == nil {
			return "#" + token + "." + add
		}
	}
	return "#" + token
}

// A windowsgui binary has no console on double-click. Keep redirected pipes
// (including the Playwright launcher) intact in explicit browser mode.
func ensureConsole() {
	if h, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE); err == nil && h != 0 {
		return
	}
	if ok, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("AllocConsole").Call(); ok != 0 {
		if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			os.Stdout, os.Stderr = f, f
		}
	}
}

func runBrowser(session host.Session, fragment string, port int, noBrowser bool) error {
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return err
	}
	session.Addr = listener.Addr().String()
	url := "http://" + session.Addr + "/" + fragment
	srv := http.Server{
		Handler:           session.Handler(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 2 * time.Minute, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 16 << 10,
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	stopped := make(chan struct{})
	go func() {
		<-ctx.Done()
		shutdown, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		srv.Shutdown(shutdown)
		close(stopped)
	}()
	access := "read-only"
	if session.OpenAdmin == nil {
		access = "administrator"
	}
	fmt.Printf("RoutePane | Windows Route Manager | %s\n\n%s\n\nKeep this private session URL to yourself. Press Ctrl+C to stop.\n", access, url)
	if !noBrowser {
		p, err := windows.UTF16PtrFromString(url)
		if err == nil {
			err = windows.ShellExecute(0, nil, p, nil, nil, windows.SW_SHOWNORMAL)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Open the URL above in your browser (%v).\n", err)
		}
	}
	if err := srv.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-stopped
	return nil
}
