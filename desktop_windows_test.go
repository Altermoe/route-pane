package main

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"testing/synctest"

	"routemgr/internal/host"
)

func TestSessionFragment(t *testing.T) {
	seed := base64.RawURLEncoding.EncodeToString([]byte(`{"interfaceIndex":4,"v6":false}`))
	for _, tc := range []struct {
		elevated    bool
		draft, want string
	}{
		{false, seed, "#token"},
		{false, "new", "#token"},
		{true, "", "#token"},
		{true, "new", "#token.new"},
		{true, seed, "#token." + seed},
		{true, "foo.bar", "#token"},
		{true, "-port 42", "#token"},
	} {
		if got := sessionFragment("token", tc.draft, tc.elevated); got != tc.want {
			t.Errorf("admin=%v draft=%q got %q, want %q", tc.elevated, tc.draft, got, tc.want)
		}
	}
}

func TestDesktopSession(t *testing.T) {
	var launches int
	session := host.Session{
		Addr: desktopHost, Token: "private",
		Assets: fstest.MapFS{"index.html": {Data: []byte("<title>RoutePilot</title>")}},
		OpenAdmin: func(draft string) error {
			if draft != "new" {
				t.Fatalf("unexpected elevated draft: %q", draft)
			}
			launches++
			return nil
		},
	}
	h := &desktopHandler{next: session.Handler()}
	const origin = "http://" + desktopHost
	for _, tc := range []struct {
		method, path, origin, token string
		want                        int
	}{
		{"GET", "/", "", "", 200},
		{"GET", "/wails/runtime", "", "", 404},
		{"POST", "/api/admin", "http://localhost", "private", 403},
		{"POST", "/api/admin", origin, "other", 401},
		{"POST", "/api/admin", origin, "private", 204},
	} {
		req := httptest.NewRequest(tc.method, origin+tc.path, strings.NewReader(`{"confirm":true,"add":true}`))
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.want || w.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("%s %s got %d, want %d with CSP", tc.method, tc.path, w.Code, tc.want)
		}
	}
	if launches != 1 {
		t.Fatalf("got %d admin launches, want one", launches)
	}
}

func TestShutdownWaitsForWriteAndRejectsLateChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started, finish, closed := make(chan struct{}), make(chan struct{}), make(chan struct{})
		h := &desktopHandler{next: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			<-finish
			w.WriteHeader(http.StatusNoContent)
		})}
		write := httptest.NewRecorder()
		go h.ServeHTTP(write, httptest.NewRequest("PATCH", "/api/routes", nil))
		<-started
		go func() { h.shutdown(); close(closed) }()
		synctest.Wait()
		select {
		case <-closed:
			t.Fatal("shutdown interrupted a write")
		default:
		}
		for _, path := range []string{"/api/routes", "/api/undo", "/api/admin"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("POST", path, nil))
			if w.Code != 503 {
				t.Errorf("%s during shutdown returned %d", path, w.Code)
			}
		}
		close(finish)
		<-closed
		if write.Code != 204 {
			t.Fatalf("in-flight change returned %d", write.Code)
		}
	})
}
