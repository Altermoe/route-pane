// Package winroute accesses the active Windows routing table via IP Helper.
package winroute

import (
	"fmt"
	"net/netip"
	"strconv"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"routepane/internal/routing"
)

type Table struct{}

var _ routing.Table = Table{}

// x/sys includes the table and row bindings, but not these netioapi.h calls.
var (
	ipHelper   = windows.NewLazySystemDLL("iphlpapi.dll")
	initialize = ipHelper.NewProc("InitializeIpForwardEntry")
	create     = ipHelper.NewProc("CreateIpForwardEntry2")
	set        = ipHelper.NewProc("SetIpForwardEntry2")
	remove     = ipHelper.NewProc("DeleteIpForwardEntry2")
	best       = ipHelper.NewProc("GetBestRoute2")
)

func (Table) Routes() ([]routing.Route, error) {
	var table *windows.MibIpForwardTable2
	if err := windows.GetIpForwardTable2(windows.AF_UNSPEC, &table); err != nil {
		return nil, fmt.Errorf("GetIpForwardTable2: %w", err)
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))

	rows := table.Rows()
	routes := make([]routing.Route, len(rows))
	for i := range rows {
		route, err := decodeRow(&rows[i])
		if err != nil {
			return nil, fmt.Errorf("GetIpForwardTable2 [%d]: %w", i, err)
		}
		routes[i] = route
	}
	return routes, nil
}

func (Table) BestRoute(dst netip.Addr) (routing.Route, netip.Addr, error) {
	var index uint32
	if dst.Zone() != "" {
		i, err := strconv.ParseUint(dst.Zone(), 10, 32)
		if err != nil || i == 0 {
			return routing.Route{}, netip.Addr{}, windows.ERROR_INVALID_PARAMETER
		}
		index = uint32(i)
	}
	if !dst.IsValid() {
		return routing.Route{}, netip.Addr{}, windows.ERROR_INVALID_PARAMETER
	}
	to := encodeAddr(dst, index)
	var row windows.MibIpForwardRow2
	var from windows.RawSockaddrInet
	// With an unspecified source Windows chooses the best source address.
	status, _, _ := syscall.SyscallN(best.Addr(), 0, uintptr(index), 0,
		uintptr(unsafe.Pointer(&to)), 0, uintptr(unsafe.Pointer(&row)), uintptr(unsafe.Pointer(&from)))
	if status != 0 {
		return routing.Route{}, netip.Addr{}, fmt.Errorf("GetBestRoute2: %w", syscall.Errno(status))
	}
	src := decodeAddr(&from)
	if !src.IsValid() {
		return routing.Route{}, netip.Addr{}, fmt.Errorf("GetBestRoute2: %w", windows.ERROR_INVALID_DATA)
	}
	route, err := decodeRow(&row)
	return route, src, err
}

func (Table) Create(route routing.Route) error {
	row, err := makeRow(route)
	if err != nil {
		return err
	}
	return writeRow(create, row)
}

func (Table) SetMetric(route routing.Route, metric uint32) error {
	row, err := currentRow(route)
	if err != nil {
		return err
	}
	row.Metric = metric
	return writeRow(set, row)
}

func (Table) Delete(route routing.Route) error {
	row, err := currentRow(route)
	if err != nil {
		return err
	}
	return writeRow(remove, row)
}

func writeRow(proc *windows.LazyProc, row *windows.MibIpForwardRow2) error {
	// NETIOAPI returns an error code directly, independent of GetLastError.
	status, _, _ := syscall.SyscallN(proc.Addr(), uintptr(unsafe.Pointer(row)))
	if status != 0 {
		return fmt.Errorf("%s: %w", proc.Name, syscall.Errno(status))
	}
	return nil
}

// Read back all properties before editing, preserving fields outside the UI
// such as lifetimes, site prefix length and route advertisement settings.
func currentRow(route routing.Route) (*windows.MibIpForwardRow2, error) {
	row, err := makeRow(route)
	if err != nil {
		return nil, err
	}
	if err := windows.GetIpForwardEntry2(row); err != nil {
		return nil, fmt.Errorf("GetIpForwardEntry2: %w", err)
	}
	got, err := decodeRow(row)
	if err != nil {
		return nil, err
	}
	if got.LUID != route.LUID || got.InterfaceIndex != route.InterfaceIndex ||
		got.Destination != route.Destination || got.NextHop != route.NextHop ||
		got.Metric != route.Metric || got.Protocol != route.Protocol ||
		got.Origin != route.Origin || got.Loopback != route.Loopback {
		return nil, fmt.Errorf("路由已变更，请刷新后重试: %w", windows.ERROR_NOT_FOUND)
	}
	return row, nil
}

func makeRow(route routing.Route) (*windows.MibIpForwardRow2, error) {
	prefix, err := netip.ParsePrefix(route.Destination)
	if err != nil || prefix != prefix.Masked() {
		return nil, fmt.Errorf("无效的目标网段: %w", windows.ERROR_INVALID_PARAMETER)
	}
	hop, err := netip.ParseAddr(route.NextHop)
	if err != nil || hop.BitLen() != prefix.Addr().BitLen() || hop.Zone() != "" {
		return nil, fmt.Errorf("无效的下一跳: %w", windows.ERROR_INVALID_PARAMETER)
	}
	if route.InterfaceIndex == 0 && route.LUID == 0 {
		return nil, fmt.Errorf("缺少接口: %w", windows.ERROR_INVALID_PARAMETER)
	}
	row := new(windows.MibIpForwardRow2)
	syscall.SyscallN(initialize.Addr(), uintptr(unsafe.Pointer(row)))
	row.InterfaceLuid = route.LUID
	row.InterfaceIndex = route.InterfaceIndex
	row.DestinationPrefix.Prefix = encodeAddr(prefix.Addr(), 0)
	row.DestinationPrefix.PrefixLength = uint8(prefix.Bits())
	row.SitePrefixLength = row.DestinationPrefix.PrefixLength
	row.NextHop = encodeAddr(hop, 0)
	row.Metric = route.Metric
	row.Protocol = windows.MIB_IPPROTO_NETMGMT
	// InitializeIpForwardEntry sets these flags to non-zero defaults.
	// Create ordinary static routes without advertising or autoconfiguration.
	row.Loopback = 0
	row.AutoconfigureAddress = 0
	row.Publish = 0
	row.Immortal = 0
	return row, nil
}

func decodeRow(row *windows.MibIpForwardRow2) (routing.Route, error) {
	dst := decodeAddr(&row.DestinationPrefix.Prefix)
	prefix := netip.PrefixFrom(dst, int(row.DestinationPrefix.PrefixLength))
	hop := decodeAddr(&row.NextHop)
	if !prefix.IsValid() || dst.BitLen() != hop.BitLen() {
		return routing.Route{}, fmt.Errorf("Windows 返回了无效的路由地址: %w", windows.ERROR_INVALID_DATA)
	}
	return routing.Route{
		Destination:    prefix.Masked().String(),
		NextHop:        hop.String(),
		InterfaceIndex: row.InterfaceIndex,
		LUID:           row.InterfaceLuid,
		Metric:         row.Metric,
		Protocol:       row.Protocol,
		Origin:         row.Origin,
		Loopback:       row.Loopback != 0,
	}, nil
}

// SOCKADDR_INET is a union whose address offset depends on its family.
func encodeAddr(addr netip.Addr, scope uint32) (raw windows.RawSockaddrInet) {
	if addr.Is4() {
		ip := (*windows.RawSockaddrInet4)(unsafe.Pointer(&raw))
		ip.Family, ip.Addr = windows.AF_INET, addr.As4()
	} else {
		ip := (*windows.RawSockaddrInet6)(unsafe.Pointer(&raw))
		ip.Family, ip.Addr, ip.Scope_id = windows.AF_INET6, addr.As16(), scope
	}
	return raw
}

// Routes identify the interface separately, so omit the zone from address text.
func decodeAddr(raw *windows.RawSockaddrInet) netip.Addr {
	switch raw.Family {
	case windows.AF_INET:
		return netip.AddrFrom4((*windows.RawSockaddrInet4)(unsafe.Pointer(raw)).Addr)
	case windows.AF_INET6:
		return netip.AddrFrom16((*windows.RawSockaddrInet6)(unsafe.Pointer(raw)).Addr)
	default:
		return netip.Addr{}
	}
}
