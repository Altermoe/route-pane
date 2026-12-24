package host

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"testing/fstest"

	"routepane/internal/routing"
)

const (
	testAddr   = "127.0.0.1:9876"
	testToken  = "test-secret-token"
	createBody = `{"destination":"198.51.100.0/24","nextHop":"192.0.2.1","interfaceIndex":4,"metric":9}`
)

// The mock has one slot so tests must use the ID actually issued over HTTP.
type fakeSystem struct {
	route    routing.Route
	lookup   netip.Addr
	writes   int
	elevated bool
}

func (s *fakeSystem) IsElevated() bool { return s.elevated }

func (s *fakeSystem) List() ([]routing.Adapter, error) {
	return []routing.Adapter{{
		Index: 4, LUID: 40, Up: true, Addresses: []string{"192.0.2.4/24"}, IPv4Metric: 15,
	}}, nil
}

func (s *fakeSystem) Routes() ([]routing.Route, error) {
	if s.route.Destination == "" {
		return nil, nil
	}
	return []routing.Route{s.route}, nil
}

func (s *fakeSystem) Create(route routing.Route) error {
	s.writes++
	s.route = route
	return nil
}

func (s *fakeSystem) SetMetric(route routing.Route, metric uint32) error {
	s.writes++
	s.route.Metric = metric
	return nil
}

func (s *fakeSystem) Delete(route routing.Route) error {
	s.writes++
	s.route = routing.Route{}
	return nil
}

func (s *fakeSystem) BestRoute(addr netip.Addr) (routing.Route, netip.Addr, error) {
	s.lookup = addr
	return s.route, netip.MustParseAddr("192.0.2.4"), nil
}

func testHandler(sys *fakeSystem) http.Handler {
	assets := fstest.MapFS{"index.html": {Data: []byte("<title>Route test</title>")}}
	return Session{Addr: testAddr, Token: testToken, Assets: assets, Service: routing.New(sys, sys)}.Handler()
}

func TestSessionElevation(t *testing.T) {
	sys := &fakeSystem{}
	calls := 0
	svc := routing.NewWithElevation(sys, sys, func(request []byte) ([]byte, error) {
		calls++
		return nil, routing.ErrElevationCancelled
	})
	h := Session{Addr: testAddr, Token: testToken, Service: svc}.Handler()
	checkResponse(t, h, apiRequest("GET", "/api/snapshot", ""), 200)
	checkResponse(t, h, apiRequest("POST", "/api/routes", "{}"), 400)
	checkResponse(t, h, apiRequest("POST", "/api/undo", `{"id":"stale"}`), 409)
	checkResponse(t, h, apiRequest("POST", "/api/undo", `{"id":"stale","before":{}}`), 400)
	untrusted := apiRequest("POST", "/api/routes", createBody)
	untrusted.Header.Del("Authorization")
	checkResponse(t, h, untrusted, 401)
	if calls != 0 {
		t.Fatal("read or invalid request prompted for elevation")
	}
	for i := 1; i <= 2; i++ {
		rec := checkResponse(t, h, apiRequest("POST", "/api/routes", createBody), 409)
		var result struct{ Code string }
		if json.Unmarshal(rec.Body.Bytes(), &result) != nil || result.Code != "elevation_cancelled" ||
			calls != i || sys.writes != 0 {
			t.Fatalf("expected cancellation on attempt %d, got %s", i, rec.Body)
		}
	}
}

func TestConcurrentRequestCannotQueueElevation(t *testing.T) {
	sys := &fakeSystem{}
	var h http.Handler
	svc := routing.NewWithElevation(sys, sys, func(request []byte) ([]byte, error) {
		// Simulate a second tab submitting while the first prompt is open.
		rec := checkResponse(t, h, apiRequest("POST", "/api/undo", `{"id":"other"}`), 409)
		if !strings.Contains(rec.Body.String(), "正在处理") {
			t.Fatalf("unexpected response to overlapping request: %s", rec.Body)
		}
		return nil, routing.ErrElevationCancelled
	})
	h = Session{Addr: testAddr, Token: testToken, Service: svc}.Handler()
	checkResponse(t, h, apiRequest("POST", "/api/routes", createBody), 409)
}

func TestLostReceiptRequiresVerification(t *testing.T) {
	sys := &fakeSystem{}
	svc := routing.NewWithElevation(sys, sys, func([]byte) ([]byte, error) {
		return nil, routing.ErrResultUnknown
	})
	h := Session{Addr: testAddr, Token: testToken, Service: svc}.Handler()
	rec := checkResponse(t, h, apiRequest("POST", "/api/routes", createBody), 502)
	var result struct{ Code string }
	if json.Unmarshal(rec.Body.Bytes(), &result) != nil || result.Code != "result_unknown" {
		t.Fatalf("expected verification prompt, got %s", rec.Body)
	}
}

func apiRequest(method, path, body string) *http.Request {
	req := httptest.NewRequest(method, "http://"+testAddr+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+testToken)
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://"+testAddr)
	}
	return req
}

func checkResponse(t *testing.T, handler http.Handler, req *http.Request, want int) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s %s returned %d, want %d, body %q", req.Method, req.URL.Path, rec.Code, want, rec.Body)
	}
	if want >= 400 {
		var body struct{ Error string }
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error == "" {
			t.Fatalf("expected JSON error, got %q", rec.Body)
		}
	}
	return rec
}

func TestLocalAccess(t *testing.T) {
	sys := &fakeSystem{elevated: true}
	h := testHandler(sys)
	req := httptest.NewRequest("GET", "http://"+testAddr+"/", nil)
	page := checkResponse(t, h, req, 200)
	if !strings.Contains(page.Body.String(), "Route test") || strings.Contains(page.Body.String(), testToken) {
		t.Fatal("expected public UI assets without the API token")
	}

	for _, tc := range []struct {
		name, method, path, header, value string
		status                            int
	}{
		{"wrong host", "GET", "/api/snapshot", "Host", "other.example:9876", 403},
		{"wrong port", "POST", "/api/routes", "Host", "127.0.0.1:9877", 403},
		{"missing bearer", "GET", "/api/snapshot", "Authorization", "", 401},
		{"invalid bearer", "POST", "/api/routes", "Authorization", "Bearer wrong", 401},
		{"wrong scheme", "POST", "/api/routes", "Authorization", "Basic " + testToken, 401},
		{"cross origin read", "GET", "/api/snapshot", "Origin", "https://other.example", 403},
		{"cross site read", "GET", "/api/snapshot", "Sec-Fetch-Site", "cross-site", 403},
		{"wrong origin port", "POST", "/api/routes", "Origin", "http://127.0.0.1:9877", 403},
		{"missing origin", "POST", "/api/routes", "Origin", "", 403},
		{"opaque origin", "PATCH", "/api/routes", "Origin", "null", 403},
		{"missing origin on delete", "DELETE", "/api/routes", "Origin", "", 403},
		{"missing origin on lookup", "POST", "/api/lookup", "Origin", "", 403},
		{"form post", "POST", "/api/routes", "Content-Type", "application/x-www-form-urlencoded", 415},
		{"malformed media parameters", "POST", "/api/routes", "Content-Type", "application/json; charset", 415},
		{"text lookup", "POST", "/api/lookup", "Content-Type", "text/plain", 415},
		{"missing media type", "POST", "/api/routes", "Content-Type", "", 415},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := apiRequest(tc.method, tc.path, createBody)
			switch {
			case tc.header == "Host":
				req.Host = tc.value
			case tc.value == "":
				req.Header.Del(tc.header)
			default:
				req.Header.Set(tc.header, tc.value)
			}
			checkResponse(t, h, req, tc.status)
		})
	}
	if sys.writes != 0 || sys.lookup.IsValid() {
		t.Fatal("rejected requests reached the backend")
	}
}

func TestRequestValidation(t *testing.T) {
	sys := &fakeSystem{elevated: true}
	h := testHandler(sys)
	for _, body := range []string{
		"", "{", "null", createBody + " {}", createBody + " garbage",
		createBody + strings.Repeat(" ", 8192),
		strings.TrimSuffix(createBody, "}") + `,"admin":true}`,
		strings.Replace(createBody, "198.51.100.0/24", "198.51.100.9/24", 1),
	} {
		checkResponse(t, h, apiRequest("POST", "/api/routes", body), 400)
	}
	checkResponse(t, h, apiRequest("POST", "/api/lookup", `{"address":"not-an-ip"}`), 400)
	sys.elevated = false
	checkResponse(t, h, apiRequest("POST", "/api/routes", createBody), 403)
	if sys.writes != 0 || sys.lookup.IsValid() {
		t.Fatal("invalid request reached the backend")
	}
}

func TestRouteLifecycle(t *testing.T) {
	sys := &fakeSystem{elevated: true}
	h := testHandler(sys)
	create := apiRequest("POST", "/api/routes", createBody)
	create.Header.Set("Content-Type", "application/json; charset=utf-8")
	checkResponse(t, h, create, 204)
	checkResponse(t, h, apiRequest("POST", "/api/routes", createBody), 409)

	rec := checkResponse(t, h, apiRequest("GET", "/api/snapshot", ""), 200)
	var snapshot routing.Snapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if !snapshot.Elevated || len(snapshot.Adapters) != 1 || len(snapshot.Routes) != 1 ||
		snapshot.Routes[0].ID == "" || snapshot.Routes[0].Metric != 9 || snapshot.Routes[0].InterfaceMetric != 15 {
		t.Fatalf("bad snapshot: %+v", snapshot)
	}
	id := snapshot.Routes[0].ID
	rec = checkResponse(t, h, apiRequest("POST", "/api/lookup", `{"address":"198.51.100.2"}`), 200)
	var lookup routing.LookupResult
	if err := json.Unmarshal(rec.Body.Bytes(), &lookup); err != nil {
		t.Fatal(err)
	}
	if lookup.Source != "192.0.2.4" || lookup.Route.ID != id || sys.lookup.String() != "198.51.100.2" {
		t.Fatalf("bad lookup: %+v", lookup)
	}

	patch := fmt.Sprintf(`{"id":%q,"expectedMetric":9,"metric":20}`, id)
	checkResponse(t, h, apiRequest("PATCH", "/api/routes", patch), 204)
	checkResponse(t, h, apiRequest("PATCH", "/api/routes", patch), 409)
	remove := fmt.Sprintf(`{"id":%q,"expectedMetric":20}`, id)
	checkResponse(t, h, apiRequest("DELETE", "/api/routes", remove), 204)
	if sys.writes != 3 || sys.route.Destination != "" {
		t.Fatalf("unexpected backend state: %+v", sys)
	}
	rec = checkResponse(t, h, apiRequest("GET", "/api/snapshot", ""), 200)
	if err := json.Unmarshal(rec.Body.Bytes(), &snapshot); err != nil || snapshot.Undo == nil {
		t.Fatal("missing undo", err)
	}
	body := fmt.Sprintf(`{"id":%q}`, snapshot.Undo.ID)
	checkResponse(t, h, apiRequest("POST", "/api/undo", `{"id":"stale"}`), 409)
	checkResponse(t, h, apiRequest("POST", "/api/undo", body), 204)
	checkResponse(t, h, apiRequest("POST", "/api/undo", body), 409)
	if sys.writes != 4 || sys.route.Metric != 20 || sys.route.Destination != "198.51.100.0/24" {
		t.Fatal("undo failed")
	}
}
