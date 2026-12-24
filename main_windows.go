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
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"time"

	"golang.org/x/sys/windows"

	"routemgr/internal/adapters"
	"routemgr/internal/host"
	"routemgr/internal/routing"
	"routemgr/internal/winroute"
)

//go:embed web/index.html web/assets
var embedded embed.FS

// Start only this executable. The optional draft is a base64url UI hint.
func openAdmin(add string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	path, err := windows.UTF16PtrFromString(self)
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	var args *uint16
	if add != "" {
		args, err = windows.UTF16PtrFromString("-add=" + add)
		if err != nil {
			return err
		}
	}
	return windows.ShellExecute(0, verb, path, args, nil, windows.SW_SHOWNORMAL)
}

func main() {
	port := flag.Int("port", 0, "loopback HTTP port (0 chooses a free port)")
	noBrowser := flag.Bool("no-browser", false, "only print the session URL")
	add := flag.String("add", "", "open the add wizard (new or encoded draft)")
	flag.Parse()
	assets, _ := fs.Sub(embedded, "web")
	if _, err := fs.Stat(assets, "assets/app.js"); err != nil {
		log.Fatal("Missing UI bundle. Run npm ci && npm run build before go build.")
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(*port)))
	if err != nil {
		log.Fatal(err)
	}
	addr := listener.Addr().String()
	secret := make([]byte, 32)
	if _, err = rand.Read(secret); err != nil {
		log.Fatal(err)
	}
	token := base64.RawURLEncoding.EncodeToString(secret)
	url := "http://" + addr + "/#" + token
	system := adapters.System{}
	if system.IsElevated() && *add != "" {
		if _, err := base64.RawURLEncoding.DecodeString(*add); *add == "new" || err == nil {
			url += "." + *add
		}
	}
	svc := routing.NewWithBackups(winroute.Table{}, system)
	session := host.Session{Addr: addr, Token: token, Assets: assets, Service: svc}
	if !system.IsElevated() {
		session.OpenAdmin = openAdmin
	}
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
	if system.IsElevated() {
		access = "administrator"
	}
	fmt.Printf("RoutePilot | Windows Route Manager | %s\n\n%s\n\nKeep this private session URL to yourself. Press Ctrl+C to stop.\n", access, url)
	if !*noBrowser {
		p, err := windows.UTF16PtrFromString(url)
		if err == nil {
			err = windows.ShellExecute(0, nil, p, nil, nil, windows.SW_SHOWNORMAL)
		}
		if err != nil {
			log.Printf("Open the URL above in your browser (%v).", err)
		}
	}
	if err := srv.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-stopped
}
