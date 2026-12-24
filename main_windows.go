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
	"time"

	"golang.org/x/sys/windows"

	"routepane/internal/adapters"
	"routepane/internal/elevation"
	"routepane/internal/host"
	"routepane/internal/routing"
	"routepane/internal/winroute"
)

// Only package the files served by the host, even in a local development build.
//
//go:embed web/index.html web/assets/app.js web/assets/logo.svg
//go:embed web/assets/style.css web/assets/topology.css web/assets/dialogs.css
var embedded embed.FS

func runElevated(request []byte) ([]byte, error) {
	reply, err := elevation.Run(request)
	switch {
	case errors.Is(err, elevation.ErrCancelled):
		return nil, routing.ErrElevationCancelled
	case errors.Is(err, elevation.ErrUncertain):
		return nil, routing.ErrResultUnknown
	case errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return nil, errors.New("Windows 拒绝了本次授权，未更改路由。请联系电脑管理员检查账户权限。")
	case err != nil:
		return nil, errors.New("无法通过 Windows 授权完成操作，未更改路由。请检查权限设置后重试。")
	default:
		return reply, nil
	}
}

func main() {
	port := flag.Int("port", 0, "browser mode on a loopback HTTP port (0 chooses a free port)")
	noBrowser := flag.Bool("no-browser", false, "browser mode, only print the session URL")
	add := flag.String("add", "", "open the add wizard (new or encoded draft)")
	helper := flag.String(elevation.HelperFlag, "", "internal single-operation helper")
	flag.Parse()
	// Helper invocations must never open a window, console, or HTTP server.
	browser, helperMode := *noBrowser, false
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "port":
			browser = true
		case elevation.HelperFlag:
			helperMode = true
		}
	})
	if helperMode {
		if len(os.Args) != 2 || os.Args[1] != "-"+elevation.HelperFlag+"="+*helper || *helper == "" {
			os.Exit(2)
		}
		svc := routing.NewWithBackups(winroute.Table{}, adapters.System{})
		if err := elevation.Serve(*helper, svc.HandleElevated); err != nil {
			os.Exit(1)
		}
		return
	}
	if browser {
		ensureConsole()
	}
	session, fragment, err := newSession(*add)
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

func newSession(add string) (host.Session, string, error) {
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
	var svc *routing.Service
	if elevated {
		svc = routing.NewWithBackups(winroute.Table{}, system)
	} else {
		svc = routing.NewWithElevation(winroute.Table{}, system, runElevated)
	}
	session := host.Session{Token: token, Assets: assets, Service: svc, Elevated: elevated}
	return session, sessionFragment(token, add), nil
}

// -add is an optional UI hint. It never requests access or submits a change.
func sessionFragment(token, add string) string {
	if add != "" {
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
		WriteTimeout: 5 * time.Minute, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 16 << 10,
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	stopped := make(chan struct{})
	go func() {
		<-ctx.Done()
		// Allow an in-flight UAC prompt, backup and rollback to finish.
		srv.Shutdown(context.Background())
		close(stopped)
	}()
	access := "elevate on demand"
	if session.Elevated {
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
