package winroute

import (
	"errors"
	"net/netip"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"routepane/internal/routing"
)

func TestWindowsBindings(t *testing.T) {
	var row windows.MibIpForwardRow2
	if unsafe.Offsetof(windows.MibIpForwardTable2{}.Table) != 8 ||
		unsafe.Sizeof(row) != 104 || unsafe.Offsetof(row.NextHop) != 44 ||
		unsafe.Offsetof(row.Metric) != 84 || unsafe.Sizeof(row.NextHop) != 28 {
		t.Fatal("unexpected netioapi.h ABI")
	}
	for _, proc := range []*windows.LazyProc{initialize, create, set, remove, best} {
		if err := proc.Find(); err != nil {
			t.Errorf("%s: %v", proc.Name, err)
		}
	}
}

func TestIPv6Scope(t *testing.T) {
	addr := netip.MustParseAddr("fe80::1")
	raw := encodeAddr(addr, 42)
	if (*windows.RawSockaddrInet6)(unsafe.Pointer(&raw)).Scope_id != 42 || decodeAddr(&raw) != addr {
		t.Fatal("incorrect IPv6 scope or address")
	}
	for _, zone := range []string{"0", "Wi-Fi", "4294967296"} {
		_, _, err := (Table{}).BestRoute(addr.WithZone(zone))
		if !errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			t.Errorf("zone %q: %v", zone, err)
		}
	}
}

func TestRowRoundTrip(t *testing.T) {
	for _, tt := range []struct{ prefix, hop string }{
		{"0.0.0.0/0", "192.0.2.1"},
		{"192.0.2.31/32", "0.0.0.0"},
		{"::/0", "fe80::cafe"},
		{"2001:db8::/64", "::"},
	} {
		t.Run(tt.prefix, func(t *testing.T) {
			want := routing.Route{
				Destination: tt.prefix, NextHop: tt.hop, InterfaceIndex: 16,
				LUID: 0x123456789abcde00, Metric: 49, Protocol: windows.MIB_IPPROTO_NETMGMT,
			}
			row, err := makeRow(want)
			if err != nil {
				t.Fatal(err)
			}
			if row.ValidLifetime != 0xffffffff || row.PreferredLifetime != 0xffffffff ||
				row.Loopback|row.AutoconfigureAddress|row.Publish|row.Immortal != 0 ||
				row.SitePrefixLength > row.DestinationPrefix.PrefixLength {
				t.Fatalf("unexpected initialized row %+v", row)
			}
			got, err := decodeRow(row)
			if err != nil || got != want {
				t.Fatalf("got %+v, %v; want %+v", got, err, want)
			}
		})
	}
}

func TestInvalidRow(t *testing.T) {
	for _, r := range []routing.Route{
		{Destination: "192.0.2.1/24", NextHop: "0.0.0.0", InterfaceIndex: 1},
		{Destination: "::/0", NextHop: "192.0.2.1", InterfaceIndex: 1},
		{Destination: "::/0", NextHop: "::"},
		{Destination: "::/0", NextHop: "fe80::1%7", InterfaceIndex: 1},
	} {
		if _, err := makeRow(r); !errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			t.Errorf("%+v: %v", r, err)
		}
	}
}

// Read-only integration tests never invoke the mutation procedures, even if
// the test process is elevated.
func TestActiveTable(t *testing.T) {
	table := Table{}
	routes, err := table.Routes()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("read %d active routes", len(routes))
	if len(routes) == 0 {
		t.Skip("empty routing table")
	}
	for _, r := range routes {
		prefix, err := netip.ParsePrefix(r.Destination)
		if err != nil || prefix != prefix.Masked() || r.LUID == 0 || r.InterfaceIndex == 0 {
			t.Fatalf("invalid route %+v", r)
		}
	}
	dst := netip.MustParseAddr("127.0.0.1")
	route, src, err := table.BestRoute(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !src.IsLoopback() || !netip.MustParsePrefix(route.Destination).Contains(dst) {
		t.Fatalf("unexpected loopback route %+v, source %v", route, src)
	}
	if _, err := currentRow(route); err != nil {
		t.Fatalf("read loopback route: %v", err)
	}
	route.Metric++
	if _, err := currentRow(route); !errors.Is(err, windows.ERROR_NOT_FOUND) {
		t.Fatalf("stale metric not rejected: %v", err)
	}
}
