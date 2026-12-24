package routing

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"syscall"
	"testing"
)

// The service tests never open a system handle. Fail on a write to any row
// except the one explicitly selected, even when routes share a prefix.
type fakeSystem struct {
	adapters []Adapter
	routes   []Route
	admin    bool
	writes   int
	lookup   netip.Addr
	bestErr  error
	listErr  error
	tableErr error
}

func (f *fakeSystem) IsElevated() bool         { return f.admin }
func (f *fakeSystem) List() ([]Adapter, error) { return f.adapters, f.listErr }
func (f *fakeSystem) Routes() ([]Route, error) { return f.routes, f.tableErr }
func (f *fakeSystem) Create(r Route) error {
	f.writes++
	f.routes = append(f.routes, r)
	return nil
}
func (f *fakeSystem) SetMetric(r Route, m uint32) error {
	f.writes++
	if r != f.routes[0] {
		return errors.New("wrong route")
	}
	f.routes[0].Metric = m
	return nil
}
func (f *fakeSystem) Delete(r Route) error {
	f.writes++
	if r != f.routes[0] {
		return errors.New("wrong route")
	}
	f.routes = f.routes[1:]
	return nil
}
func (f *fakeSystem) BestRoute(dst netip.Addr) (Route, netip.Addr, error) {
	f.lookup = dst
	return f.routes[1], netip.MustParseAddr("fe80::4"), f.bestErr
}

func fixture() (*Service, *fakeSystem) {
	f := &fakeSystem{
		admin: true,
		adapters: []Adapter{{
			Index: 6, IPv6Index: 9, LUID: 12345, Up: true,
			IPv4Metric: 20, IPv6Metric: 40, Addresses: []string{"192.0.2.4/24", "fe80::4/64"},
		}},
		routes: []Route{
			{Destination: "0.0.0.0/0", NextHop: "192.0.2.1", InterfaceIndex: 6, LUID: 12345, Metric: 5, Protocol: 3},
			{Destination: "::/0", NextHop: "fe80::1", InterfaceIndex: 9, LUID: 12345, Metric: 0, Protocol: 19, Origin: 2},
		},
	}
	return New(f, f), f
}

func metric(n uint32) *uint32 { return &n }

func requireStatus(t *testing.T, err error, want int) {
	t.Helper()
	if err == nil || StatusCode(err) != want {
		t.Fatalf("error %v, want error with status %d", err, want)
	}
}

func TestSnapshotAndLookup(t *testing.T) {
	s, f := fixture()
	f.admin = false
	state, err := s.Snapshot()
	if err != nil || state.Elevated || len(state.Routes) != 2 {
		t.Fatalf("snapshot %+v, error %v", state, err)
	}
	a, b := state.Routes[0], state.Routes[1]
	if a.ID == "" || a.ID == b.ID || !a.Editable || b.Editable || a.InterfaceMetric != 20 || b.InterfaceMetric != 40 {
		t.Fatalf("routes %+v", state.Routes)
	}
	if f.routes[0].ID != "" {
		t.Fatal("snapshot wrote back to native rows")
	}
	match, err := s.Lookup(" fe80::8%9 ")
	if err != nil || f.lookup.String() != "fe80::8%9" || match.Route != b || match.Source != "fe80::4" {
		t.Fatalf("lookup %+v, address %v, error %v", match, f.lookup, err)
	}
	f.lookup = netip.Addr{}
	for _, dst := range []string{"host..example", "fe80::1%WLAN", "::ffff:10.0.0.1", "10.0.0.1/8"} {
		_, err := s.Lookup(dst)
		requireStatus(t, err, 400)
	}
	if f.lookup.IsValid() {
		t.Fatal("sent invalid address to native lookup")
	}
	for code, status := range map[syscall.Errno]int{2: 400, 87: 400, 1168: 409, 1231: 409, 1232: 409, 42: 500} {
		f.bestErr = fmt.Errorf("GetBestRoute2: %w", code)
		_, err = s.Lookup("fe80::1%1234567")
		requireStatus(t, err, status)
	}
}

func TestUnavailableBackend(t *testing.T) {
	s, f := fixture()
	req := CreateRequest{"198.51.100.0/24", "", 6, metric(1), false}
	f.listErr = errors.New("adapter read failed")
	_, err := s.Snapshot()
	requireStatus(t, err, 500)
	_, err = s.Lookup("2001:db8::1")
	requireStatus(t, err, 500)
	requireStatus(t, s.Create(req), 500)

	f.listErr = nil
	f.tableErr = errors.New("route read failed")
	_, err = s.Snapshot()
	requireStatus(t, err, 500)
	requireStatus(t, s.Create(req), 500)
	change := ChangeRequest{routeID(f.routes[0]), metric(5), nil}
	requireStatus(t, s.Delete(change), 500)
	if f.writes != 0 {
		t.Fatal("wrote after read failure")
	}

	f.tableErr = nil
	f.adapters, f.routes = nil, nil
	empty, err := s.Snapshot()
	if err != nil || empty.Routes == nil || empty.Adapters == nil {
		t.Fatalf("empty collections should serialize as arrays: %+v, %v", empty, err)
	}
}

func TestCreateRoutes(t *testing.T) {
	s, f := fixture()
	for _, tc := range []struct {
		req      CreateRequest
		dst, hop string
	}{
		{CreateRequest{" 198.51.100.0/24 ", "", 6, metric(0), false}, "198.51.100.0/24", "0.0.0.0"},
		{CreateRequest{"2001:0db8::/32", "fe80::1%9", 9, metric(maxMetric), false}, "2001:db8::/32", "fe80::1"},
		{CreateRequest{"2001:db8::1/128", "", 9, metric(4), false}, "2001:db8::1/128", "::"},
		{CreateRequest{"0.0.0.0/0", "192.0.2.254", 6, metric(1), false}, "0.0.0.0/0", "192.0.2.254"},
	} {
		if err := s.Create(tc.req); err != nil {
			t.Fatal(err)
		}
		got := f.routes[len(f.routes)-1]
		want := Route{
			Destination: tc.dst, NextHop: tc.hop, InterfaceIndex: tc.req.InterfaceIndex,
			LUID: 12345, Protocol: 3, Metric: *tc.req.Metric,
		}
		if got != want {
			t.Fatalf("created %+v, want %+v", got, want)
		}
		req := tc.req
		req.Metric = metric(12)
		requireStatus(t, s.Create(req), 409)
	}
	if f.writes != 4 {
		t.Fatalf("%d writes", f.writes)
	}
}

func TestRejectInvalidCreate(t *testing.T) {
	s, f := fixture()
	for _, req := range []CreateRequest{
		{"10.0.0.999", "", 6, metric(1), false},
		{"10.0.0.1/24", "", 6, metric(1), false},
		{"2001:db8::1/32", "", 9, metric(1), false},
		{"::ffff:10.0.0.0/120", "", 9, metric(1), false},
		{"10.0.0.0/24", "", 6, nil, false},
		{"10.0.0.0/24", "", 6, metric(maxMetric + 1), false},
		{"10.0.0.0/24", "", 0, metric(2), false},
		{"10.0.0.0/24", "::1", 6, metric(1), false},
		{"10.0.0.0/24", "host..example", 6, metric(1), false},
		{"10.0.0.0/24", "192.0.2.4", 6, metric(1), false},
		{"10.0.0.0/24", "225.0.0.1", 6, metric(1), false},
		{"10.0.0.0/24", "255.255.255.255", 6, metric(1), false},
		{"2001:db8::/32", "fe80::2%6", 9, metric(1), false},
	} {
		t.Run(req.Destination+" "+req.NextHop, func(t *testing.T) {
			requireStatus(t, s.Create(req), 400)
		})
	}
	req := CreateRequest{"198.51.100.1/24", "", 6, metric(1), false}
	if err := s.Create(req); err == nil || !strings.Contains(err.Error(), "198.51.100.0/24") {
		t.Fatalf("missing CIDR correction: %v", err)
	}
	req.Destination = "198.51.100.0/24"
	f.adapters[0].Up = false
	requireStatus(t, s.Create(req), 409)
	f.adapters[0].Up = true
	f.adapters[0].Addresses = []string{"fe80::4/64"}
	requireStatus(t, s.Create(req), 409)
	f.adapters = nil
	requireStatus(t, s.Create(req), 409)
	if f.writes != 0 {
		t.Fatal("invalid request reached native write")
	}
}

func TestMutationsRequirePrivilegesAndStaticRoute(t *testing.T) {
	s, f := fixture()
	r := &f.routes[0]
	change := ChangeRequest{routeID(*r), metric(5), metric(20)}
	f.admin = false
	requireStatus(t, s.Create(CreateRequest{"198.51.100.0/24", "", 6, metric(1), false}), 403)
	requireStatus(t, s.Update(change), 403)
	requireStatus(t, s.Delete(change), 403)
	f.admin = true
	for _, bad := range []ChangeRequest{
		{"", metric(5), metric(1)}, {change.ID, nil, metric(1)},
		{change.ID, metric(5), nil}, {change.ID, metric(5), metric(maxMetric + 1)},
	} {
		requireStatus(t, s.Update(bad), 400)
	}
	for _, row := range []Route{{Protocol: 2}, {Protocol: 19}, {Protocol: 3, Origin: 2}, {Protocol: 3, Loopback: true}} {
		r.Protocol, r.Origin, r.Loopback = row.Protocol, row.Origin, row.Loopback
		r.Editable = true // Must re-evaluate from current native fields.
		requireStatus(t, s.Update(change), 403)
		requireStatus(t, s.Delete(change), 403)
	}
	if f.writes != 0 {
		t.Fatal("unexpected write")
	}
}

func TestUpdateDeleteAndStaleRows(t *testing.T) {
	s, f := fixture()
	state, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	req := ChangeRequest{state.Routes[0].ID, metric(5), metric(0)}
	f.routes[0].LUID++ // Reused interface index after reconnect.
	requireStatus(t, s.Delete(req), 409)
	f.routes[0].LUID--
	if err := s.Update(req); err != nil || f.routes[0].Metric != 0 || routeID(f.routes[0]) != req.ID {
		t.Fatalf("updated %+v: %v", f.routes[0], err)
	}
	requireStatus(t, s.Update(req), 409)
	requireStatus(t, s.Delete(req), 409)
	req.ExpectedMetric = metric(0)
	if err := s.Update(req); err != nil || f.writes != 1 {
		t.Fatalf("no-op performed a write, %v", err)
	}
	req.Metric = nil
	if err := s.Delete(req); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, s.Delete(req), 409)
	if f.writes != 2 || len(f.routes) != 1 {
		t.Fatalf("%d writes, %d routes", f.writes, len(f.routes))
	}
}

func TestConcurrentEdits(t *testing.T) {
	s, f := fixture()
	id := routeID(f.routes[0])
	results := make(chan error, 2)
	for _, m := range []uint32{1, 2} {
		go func() { results <- s.Update(ChangeRequest{id, metric(5), metric(m)}) }()
	}
	a, b := <-results, <-results
	if a == nil {
		a, b = b, a
	}
	requireStatus(t, a, 409)
	if b != nil || f.writes != 1 {
		t.Fatalf("want one successful edit: %v, %v", a, b)
	}
}

func TestWin32Errors(t *testing.T) {
	for code, status := range map[syscall.Errno]int{5: 403, 87: 400, 1168: 409, 5010: 409, 183: 409, 42: 500} {
		requireStatus(t, writeError(fmt.Errorf("IP Helper: %w", code)), status)
	}
}
