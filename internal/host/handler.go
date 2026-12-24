// Package host exposes a single local Windows route manager session.
package host

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"strings"
	"sync/atomic"

	"routepane/internal/routing"
)

type Session struct {
	Addr, Token string
	Assets      fs.FS
	Service     *routing.Service
	Elevated    bool
}

func (s Session) Handler() http.Handler {
	addr, token, assets, svc := s.Addr, s.Token, s.Assets, s.Service
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/snapshot", func(w http.ResponseWriter, r *http.Request) {
		snapshot, err := svc.Snapshot()
		respond(w, snapshot, err)
	})
	mux.HandleFunc("GET /api/retention", func(w http.ResponseWriter, r *http.Request) {
		info, err := svc.Retention(r.URL.Query().Get("id"))
		respond(w, info, err)
	})
	mux.HandleFunc("POST /api/lookup", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Address string `json:"address"`
		}
		if !decode(w, r, &input) {
			return
		}
		result, err := svc.LookupContext(r.Context(), input.Address)
		respond(w, result, err)
	})
	var writing atomic.Bool
	mux.HandleFunc("POST /api/routes", mutation(&writing, svc.Create))
	mux.HandleFunc("PATCH /api/routes", mutation(&writing, svc.Update))
	mux.HandleFunc("DELETE /api/routes", mutation(&writing, svc.Delete))
	mux.HandleFunc("POST /api/undo", mutation(&writing, svc.Undo))

	// Keep the served file set explicit. Never expose directory listings.
	for path, name := range map[string]string{
		"/{$}":                 "index.html",
		"/assets/app.js":       "assets/app.js",
		"/assets/style.css":    "assets/style.css",
		"/assets/topology.css": "assets/topology.css",
		"/assets/dialogs.css":  "assets/dialogs.css",
		"/assets/logo.svg":     "assets/logo.svg",
	} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFileFS(w, r, assets, name)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		if r.Host != addr {
			fail(w, 403, "请从本机服务地址访问")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			origin := r.Header.Get("Origin")
			if ((r.Method != http.MethodGet || origin != "") && origin != "http://"+addr) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				fail(w, 403, "请求来源无效")
				return
			}
			if token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
				fail(w, 401, "会话无效，请从 RoutePane 服务窗口重新打开完整链接。")
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func mutation[T any](writing *atomic.Bool, fn func(T) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input T
		if !decode(w, r, &input) {
			return
		}
		// Concurrent clicks or tabs must not queue another UAC prompt.
		if !writing.CompareAndSwap(false, true) {
			fail(w, 409, "正在处理上一次更改，请等待完成后再操作。")
			return
		}
		defer writing.Store(false)
		respond(w, nil, fn(input))
	}
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || media != "application/json" {
		fail(w, 415, "仅接受 JSON 格式的请求")
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		fail(w, 400, "请求内容或字段格式无效")
		return false
	}
	return true
}

func respond(w http.ResponseWriter, v any, err error) {
	if err != nil {
		status := routing.StatusCode(err)
		detail := map[string]string{"error": err.Error()}
		switch {
		case errors.Is(err, routing.ErrElevationCancelled):
			detail["code"] = "elevation_cancelled"
		case status == http.StatusBadGateway:
			detail["code"] = "result_unknown"
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(detail)
	} else if v == nil {
		w.WriteHeader(http.StatusNoContent)
	} else {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(v)
	}
}

func fail(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
