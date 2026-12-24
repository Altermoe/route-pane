package routing

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"testing"
)

type resolverFixture struct {
	*fakeSystem
	tried []netip.Addr
}

func (f *resolverFixture) BestRoute(dst netip.Addr) (Route, netip.Addr, error) {
	f.tried = append(f.tried, dst)
	if dst.Is6() {
		return Route{}, netip.Addr{}, winNetworkUnreachable
	}
	return f.routes[0], netip.MustParseAddr("192.0.2.4"), nil
}

func TestResolvedIPs(t *testing.T) {
	_, f := fixture()
	sys := &resolverFixture{fakeSystem: f}
	s := New(sys, sys)
	s.resolve = func(ctx context.Context, network, name string) ([]netip.Addr, error) {
		if _, ok := ctx.Deadline(); !ok || network != "ip" || name != "corp.example" {
			t.Fatal("missing DNS deadline or incorrect host")
		}
		return []netip.Addr{
			netip.MustParseAddr("2001:db8::7"), netip.MustParseAddr("::ffff:192.0.2.27"),
			netip.MustParseAddr("192.0.2.27"), netip.MustParseAddr("192.0.2.28"),
		}, nil
	}
	ret, err := s.Lookup(" corp.example ")
	if err != nil || ret.Address != "192.0.2.27" || ret.Source != "192.0.2.4" || len(sys.tried) != 2 ||
		!reflect.DeepEqual(ret.Addresses, []string{"2001:db8::7", "192.0.2.27", "192.0.2.28"}) {
		t.Fatalf("unexpected query %+v; err=%v; tried=%v", ret, err, sys.tried)
	}
}

func TestDNSValidation(t *testing.T) {
	s, f := fixture()
	queries := 0
	s.resolve = func(context.Context, string, string) ([]netip.Addr, error) {
		queries++
		return nil, errors.New("DNS failure")
	}
	for _, address := range []string{"", "https://example.com", "user@example.com", "example.com:80", "host..example", "-x.example", "1.2.3.256", "192.168.0.2/32", "company.intranet/file", "fe80::1%bad", "foo\nbar.com"} {
		_, err := s.Lookup(address)
		requireStatus(t, err, 400)
	}
	if queries != 0 || f.lookup.IsValid() {
		t.Fatal("invalid address triggered lookup")
	}
	_, err := s.Lookup("host.example")
	requireStatus(t, err, 400)
	if queries != 1 || f.lookup.IsValid() {
		t.Fatal("DNS failure must not look up a route")
	}
}

func TestSingleAddressCreate(t *testing.T) {
	for _, tc := range []struct {
		input, expected string
		index           uint32
	}{
		{" 198.51.100.4 ", "198.51.100.4/32", 6},
		{"2001:0db8::1", "2001:db8::1/128", 9},
	} {
		s, f := fixture()
		if err := s.Create(CreateRequest{Destination: tc.input, InterfaceIndex: tc.index, Metric: metric(5)}); err != nil {
			t.Fatal(err)
		}
		if got := f.routes[len(f.routes)-1].Destination; got != tc.expected {
			t.Fatalf("want %s, got %s", tc.expected, got)
		}
	}
}
