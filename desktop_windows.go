package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"routemgr/internal/host"
)

// Wails v3 intercepts http://wails.localhost inside the Windows WebView.
// No network listener or DNS lookup is involved.
const desktopHost = "wails.localhost"

// Wait for any active changes (including backup and rollback) before exit.
// Late requests must not start a new change once shutdown has begun.
type desktopHandler struct {
	next    http.Handler
	mu      sync.Mutex
	writes  sync.WaitGroup
	closing bool
}

func (d *desktopHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/routes" || r.URL.Path == "/api/undo" || r.URL.Path == "/api/admin" {
		d.mu.Lock()
		if d.closing {
			d.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(`{"error":"RoutePilot 正在退出。"}`))
			return
		}
		d.writes.Add(1)
		d.mu.Unlock()
		defer d.writes.Done()
	}
	d.next.ServeHTTP(w, r)
}

func (d *desktopHandler) shutdown() {
	d.mu.Lock()
	d.closing = true
	d.mu.Unlock()
	d.writes.Wait()
}

func runDesktop(session host.Session, fragment string) error {
	cache, err := os.UserCacheDir()
	if err != nil {
		return fmt.Errorf("无法确定 WebView2 数据目录。%w", err)
	}
	profile, title := "user", "RoutePilot · Windows 路由管理"
	if session.OpenAdmin == nil {
		profile, title = "admin", title+"（管理员）"
	}
	session.Addr = desktopHost
	handler := &desktopHandler{next: session.Handler()}
	app := application.New(application.Options{
		Name: "RoutePilot",
		Windows: application.WindowsOptions{
			WebviewUserDataPath: filepath.Join(cache, "RoutePilot", "WebView2", profile),
		},
		Assets: application.AssetOptions{
			// The UI needs only the existing allow-listed assets and session API.
			// Do not expose the framework's additional runtime endpoints.
			Middleware:     func(http.Handler) http.Handler { return handler },
			DisableLogging: true,
		},
		OnShutdown: handler.shutdown,
		ErrorHandler: func(err error) {
			var fatal *application.FatalError
			if errors.As(err, &fatal) {
				showStartupError(err)
			}
		},
	})
	if version, _ := app.Env.Info().PlatformInfo["WebView2"].(string); version == "" {
		return errors.New("未检测到 Microsoft Edge WebView2 运行时。请安装或修复 WebView2 后重试，或使用 RoutePilot.exe -port 0 在浏览器中打开。")
	}
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: title, URL: "/" + fragment,
		Width: 1280, Height: 820, MinWidth: 720, MinHeight: 480,
		BackgroundColour:   application.NewRGB(244, 247, 251),
		ZoomControlEnabled: true,
		Permissions: map[application.PermissionType]application.Permission{
			application.PermissionMicrophone:    application.PermissionDeny,
			application.PermissionCamera:        application.PermissionDeny,
			application.PermissionGeolocation:   application.PermissionDeny,
			application.PermissionNotifications: application.PermissionDeny,
			application.PermissionClipboardRead: application.PermissionDeny,
		},
	})
	return app.Run()
}
