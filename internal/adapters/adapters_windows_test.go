package adapters

import (
	"math"
	"net"
	"net/netip"
	"slices"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func socketAddress(s string) windows.SocketAddress {
	ip := netip.MustParseAddr(s)
	addr := windows.SocketAddress{Sockaddr: new(syscall.RawSockaddrAny)}
	if ip.Is4() {
		v4 := (*syscall.RawSockaddrInet4)(unsafe.Pointer(addr.Sockaddr))
		v4.Family, v4.Addr = windows.AF_INET, ip.As4()
		addr.SockaddrLength = int32(unsafe.Sizeof(*v4))
	} else {
		v6 := (*syscall.RawSockaddrInet6)(unsafe.Pointer(addr.Sockaddr))
		v6.Family, v6.Addr = windows.AF_INET6, ip.As16()
		addr.SockaddrLength = int32(unsafe.Sizeof(*v6))
	}
	return addr
}

func TestDecodeDualStack(t *testing.T) {
	name, err := windows.UTF16PtrFromString("测试适配器")
	if err != nil {
		t.Fatal(err)
	}
	row := windows.IpAdapterAddresses{
		IfIndex: 7, Ipv6IfIndex: 8, Luid: 0xfeed,
		FriendlyName: name,
		IfType:       windows.IF_TYPE_ETHERNET_CSMACD, OperStatus: windows.IfOperStatusUp,
		PhysicalAddress: [8]byte{0x02, 1, 2, 3, 4, 0xef}, PhysicalAddressLength: 6,
		Ipv4Metric: 15, Ipv6Metric: 55, TransmitLinkSpeed: 1_000_000_000,
		FirstUnicastAddress: &windows.IpAdapterUnicastAddress{
			Address: socketAddress("192.0.2.8"), OnLinkPrefixLength: 24,
			Next: &windows.IpAdapterUnicastAddress{
				Address: socketAddress("2001:db8::a"), OnLinkPrefixLength: 64,
			},
		},
		FirstGatewayAddress: &windows.IpAdapterGatewayAddress{
			Address: socketAddress("192.0.2.1"),
			Next:    &windows.IpAdapterGatewayAddress{Address: socketAddress("fe80::1")},
		},
	}
	got := decodeAdapter(&row)
	if got.Name != "测试适配器" || got.MAC != "02:01:02:03:04:ef" || !got.Up ||
		got.Index != 7 || got.IPv6Index != 8 || got.LUID != 0xfeed ||
		got.IPv4Metric != 15 || got.IPv6Metric != 55 || got.Speed != 1_000_000_000 ||
		!slices.Equal(got.Addresses, []string{"192.0.2.8/24", "2001:db8::a/64"}) ||
		!slices.Equal(got.Gateways, []string{"192.0.2.1", "fe80::1"}) {
		t.Fatalf("unexpected adapter: %+v", got)
	}
}

func TestDecodeIPv6Only(t *testing.T) {
	got := decodeAdapter(&windows.IpAdapterAddresses{
		Ipv6IfIndex: 4, Mtu: math.MaxUint32,
		ReceiveLinkSpeed: math.MaxUint64, TransmitLinkSpeed: math.MaxUint64,
	})
	if got.Index != 4 || got.IPv6Index != 4 || got.MTU != 0 || got.Speed != 0 ||
		got.Up || got.Addresses == nil || got.Gateways == nil {
		t.Fatalf("unexpected IPv6-only adapter: %+v", got)
	}
}

func TestReadLocalInterfaces(t *testing.T) {
	sys := System{}
	rows, err := sys.List()
	if err != nil {
		t.Fatal(err)
	}
	foundLoopback := false
	for _, row := range rows {
		if row.Index == 0 || row.Name == "" || row.LUID == 0 {
			t.Fatal("expected a Windows interface index, name and LUID")
		}
		if row.Type == windows.IF_TYPE_SOFTWARE_LOOPBACK {
			iface, err := net.InterfaceByIndex(int(row.Index))
			if err != nil || iface.Name != row.Name || iface.Flags&net.FlagLoopback == 0 {
				t.Fatalf("loopback differs from net.InterfaceByIndex, err=%v", err)
			}
			foundLoopback = true
		}
	}
	if !foundLoopback {
		t.Fatal("Windows loopback was not returned")
	}
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	if sys.IsElevated() != token.IsElevated() {
		t.Fatal("elevation differs from Windows process token")
	}
	t.Logf("read %d interfaces", len(rows))
}
