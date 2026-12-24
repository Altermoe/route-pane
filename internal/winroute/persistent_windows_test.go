package winroute

import (
	"errors"
	"net/netip"
	"slices"
	"testing"

	"golang.org/x/sys/windows"

	"routepane/internal/routing"
)

func persistentFixture() routing.Route {
	return routing.Route{Destination: "192.0.2.0/24", NextHop: "10.0.0.1",
		InterfaceIndex: 9, LUID: 0x12345, Protocol: windows.MIB_IPPROTO_NETMGMT}
}

func TestPersistentStoreParser(t *testing.T) {
	r := persistentFixture()
	const line = "192.0.2.0/24 9 10.0.0.1 0 True\r\n"
	const others = "192.0.2.0/24 8 10.0.0.1 4 False\n192.0.2.0/24 9 10.0.0.2 42 True\n"
	if got, err := parsePersistent(others+line+"done\r\n", r); err != nil || got == nil || *got != 0 {
		t.Fatalf("metric zero must differ from missing: %v, %v", got, err)
	}
	if got, err := parsePersistent(others+"done\r\n", r); err != nil || got != nil {
		t.Fatalf("expected missing: %v, %v", got, err)
	}
	for _, bad := range []string{"", line, line + line + "done", "truncated\ndone",
		"192.0.2.0/24 9 10.0.0.1 3 False\ndone", "192.0.2.0/24 9 10.0.0.1 65536 True\ndone"} {
		if _, err := parsePersistent(bad, r); err == nil {
			t.Errorf("accepted incomplete, special or ambiguous row: %q", bad)
		}
	}
	r.Destination, r.NextHop = "2001:db8::/32", "fe80::1"
	got, err := parsePersistent("2001:DB8::/32 9 fe80::1%9 65535 True\ndone", r)
	if err != nil || got == nil || *got != 65535 {
		t.Fatalf("scoped IPv6: %v, %v", got, err)
	}
	if _, err := parsePersistent("2001:DB8::/32 9 fe80::1%4 65535 True\ndone", r); err == nil {
		t.Error("mismatched scope not rejected")
	}
}

func TestPersistentCommands(t *testing.T) {
	r := persistentFixture()
	before, after := uint32(0), uint32(7)
	args, err := persistentArgs(r, nil, &after)
	if err != nil || !slices.Equal(args, []string{"interface", "ipv4", "add", "route",
		"prefix=192.0.2.0/24", "interface=9", "nexthop=10.0.0.1", "metric=7", "store=persistent"}) {
		t.Fatalf("add command: %q %v", args, err)
	}
	r.Destination, r.NextHop = "::/0", "::"
	args, err = persistentArgs(r, &after, &before)
	if err != nil || !slices.Equal(args, []string{"interface", "ipv6", "set", "route",
		"prefix=::/0", "interface=9", "nexthop=::", "metric=0", "store=persistent"}) {
		t.Fatalf("set command: %q %v", args, err)
	}
	args, err = persistentArgs(r, &after, nil)
	if err != nil || !slices.Equal(args, []string{"interface", "ipv6", "delete", "route",
		"prefix=::/0", "interface=9", "nexthop=::", "store=persistent"}) {
		t.Fatalf("delete command: %q %v", args, err)
	}
	for _, mutate := range []func(*routing.Route){
		func(r *routing.Route) { r.NextHop = "10.0.0.1 store=active" },
		func(r *routing.Route) { r.NextHop = "fe80::1%9" },
		func(r *routing.Route) { r.Destination = "192.0.2.1/24" },
		func(r *routing.Route) { r.LUID = 0 },
		func(r *routing.Route) { r.Protocol = 19 },
		func(r *routing.Route) { r.Origin = 1 },
		func(r *routing.Route) { r.Loopback = true },
	} {
		r := persistentFixture()
		mutate(&r)
		if _, err := persistentArgs(r, nil, &after); err == nil {
			t.Errorf("accepted invalid or protected route %+v", r)
		}
	}
	after = 65536
	if _, err := persistentArgs(r, &before, &after); err == nil {
		t.Error("unsupported metric accepted")
	}
}

func TestPersistentCAS(t *testing.T) {
	r := persistentFixture()
	old, next, other := uint32(7), uint32(8), uint32(9)
	for _, tt := range []struct {
		name                          string
		before, current, after, saved *uint32
		wantWrite, wantErr            bool
	}{
		{"create", nil, nil, &old, &old, true, false},
		{"edit", &old, &old, &next, &next, true, false},
		{"remove", &old, &old, nil, nil, true, false},
		{"unchanged", &old, &old, &old, &old, false, false},
		{"stale", &old, &other, &next, nil, false, true},
		{"replaced", nil, &old, &next, nil, false, true},
		{"missing", &old, nil, nil, nil, false, true},
		{"write ignored", &old, &old, &next, &old, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			written := false
			read := func(routing.Route) (*uint32, error) {
				if written {
					return tt.saved, nil
				}
				return tt.current, nil
			}
			err := changePersistent(r, tt.before, tt.after, read, func([]string) error { written = true; return nil })
			if (err != nil) != tt.wantErr || written != tt.wantWrite {
				t.Fatalf("write=%t, err=%v", written, err)
			}
			var attempted interface{ Attempted() bool }
			if (errors.As(err, &attempted) && attempted.Attempted()) != (written && tt.wantErr) {
				t.Fatalf("wrong attempted marker: %v", err)
			}
		})
	}
	failure := errors.New("policy store failed")
	err := changePersistent(r, nil, &next, func(routing.Route) (*uint32, error) { return nil, failure },
		func([]string) error { t.Fatal("write after read failure"); return nil })
	if !errors.Is(err, failure) {
		t.Errorf("read error not propagated: %v", err)
	}
	written := false
	err = changePersistent(r, nil, &next, func(routing.Route) (*uint32, error) {
		if written {
			return nil, failure
		}
		return nil, nil
	}, func([]string) error { written = true; return nil })
	var attempted interface{ Attempted() bool }
	if !errors.Is(err, failure) || !errors.As(err, &attempted) || !attempted.Attempted() {
		t.Errorf("post-write read failure must trigger reconciliation: %v", err)
	}
}

// The only real policy store call in this suite is read-only.
func TestReadPersistentStore(t *testing.T) {
	if _, err := (Table{}).PersistentMetric(persistentFixture()); err != nil {
		t.Fatal(err)
	}
}

func TestCheckActiveBeforePersistent(t *testing.T) {
	route, _, err := (Table{}).BestRoute(netip.MustParseAddr("127.0.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := checkActive(route, &route.Metric); err != nil {
		t.Fatalf("existing row: %v", err)
	}
	if err := checkActive(route, nil); !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		t.Fatalf("collision: %v", err)
	}
	route.Protocol++
	if err := checkActive(route, &route.Metric); !errors.Is(err, windows.ERROR_NOT_FOUND) {
		t.Fatalf("protocol change: %v", err)
	}
	route.Destination = "192.0.2.201/32"
	route.NextHop = "192.0.2.202"
	if err := checkActive(route, nil); err != nil {
		t.Fatalf("absent row: %v", err)
	}
	route.LUID++
	if err := checkActive(route, nil); !errors.Is(err, windows.ERROR_NOT_FOUND) {
		t.Fatalf("reused index: %v", err)
	}
}
