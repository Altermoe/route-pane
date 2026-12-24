// Package host exposes a single local Windows route manager session.
package host

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/netip"
	"strings"

	"routemgr/internal/routing"
)

type Session struct {
	Addr, Token string
	Assets      fs.FS
	Service     *routing.Service
	OpenAdmin   func(add string) error
}

type Draft struct {
	InterfaceIndex uint32 `json:"interfaceIndex"`
	NextHop        string `json:"nextHop"`
	V6             bool   `json:"v6"`
	Destination    string `json:"destination,omitempty"`
}

// Only a typed, encoded UI hint crosses the UAC boundary. It never authorizes
// a write and contains no session token, executable path, or arbitrary flag.
func (d *Draft) valid() bool {
	if d.NextHop != "" {
		ip, err := netip.ParseAddr(d.NextHop)
		if err != nil || ip.Zone() != "" || ip.Is6() != d.V6 {
			return false
		}
	}
	if d.Destination != "" {
		p, err := netip.ParsePrefix(d.Destination)
		if err != nil || p.Addr().Is6() != d.V6 || p != p.Masked() {
			return false
		}
	}
	return true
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
	mux.HandleFunc("POST /api/routes", mutation(svc.Create))
	mux.HandleFunc("PATCH /api/routes", mutation(svc.Update))
	mux.HandleFunc("DELETE /api/routes", mutation(svc.Delete))
	mux.HandleFunc("POST /api/undo", mutation(svc.Undo))
	if s.OpenAdmin != nil {
		mux.HandleFunc("POST /api/admin", func(w http.ResponseWriter, r *http.Request) {
			var input struct {
				Confirm bool   `json:"confirm"`
				Add     bool   `json:"add"`
				Seed    *Draft `json:"seed"`
			}
			if !decode(w, r, &input) {
				return
			}
			if !input.Confirm {
				fail(w, 400, "请确认打开管理员窗口")
				return
			}
			var add string
			if input.Add {
				add = "new"
			}
			if input.Seed != nil {
				if !input.Add || !input.Seed.valid() {
					fail(w, 400, "无效的预填路径。")
					return
				}
				raw, _ := json.Marshal(input.Seed)
				add = base64.RawURLEncoding.EncodeToString(raw)
			}
			if err := s.OpenAdmin(add); err != nil {
				fail(w, 409, "管理员启动已取消或被系统拒绝。可以右键单击 RoutePilot.exe，选择“以管理员身份运行”。")
				return
			}
			respond(w, nil, nil)
		})
	}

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
				fail(w, 401, "会话无效，请从 RoutePilot 服务窗口重新打开完整链接。")
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func mutation[T any](fn func(T) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input T
		if decode(w, r, &input) {
			respond(w, nil, fn(input))
		}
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
		fail(w, routing.StatusCode(err), err.Error())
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
