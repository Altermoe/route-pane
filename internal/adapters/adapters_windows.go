// Package adapters reads interface information from Windows IP Helper.
package adapters

import (
	"math"
	"net"
	"net/netip"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"

	"routepane/internal/routing"
)

type System struct{}

var _ routing.Interfaces = System{}

func (System) IsElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

func (System) List() ([]routing.Adapter, error) {
	const flags = windows.GAA_FLAG_INCLUDE_GATEWAYS | windows.GAA_FLAG_INCLUDE_PREFIX |
		windows.GAA_FLAG_SKIP_ANYCAST | windows.GAA_FLAG_SKIP_MULTICAST | windows.GAA_FLAG_SKIP_DNS_SERVER

	// GetAdaptersAddresses places a linked list and all its data in this
	// buffer. The required size can grow if interfaces change during a retry.
	size := uint32(15 * 1024)
	for {
		buf := make([]byte, size)
		head := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, flags, 0, head, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW && size > uint32(len(buf)) {
			continue
		}
		if err == windows.ERROR_NO_DATA || (err == nil && size == 0) {
			return []routing.Adapter{}, nil
		}
		if err != nil {
			return nil, os.NewSyscallError("GetAdaptersAddresses", err)
		}

		list := make([]routing.Adapter, 0)
		for row := head; row != nil; row = row.Next {
			list = append(list, decodeAdapter(row))
		}
		return list, nil
	}
}

func decodeAdapter(row *windows.IpAdapterAddresses) routing.Adapter {
	a := routing.Adapter{
		Index:       row.IfIndex,
		IPv6Index:   row.Ipv6IfIndex,
		LUID:        row.Luid,
		Name:        windows.UTF16PtrToString(row.FriendlyName),
		Description: windows.UTF16PtrToString(row.Description),
		Type:        row.IfType,
		Up:          row.OperStatus == windows.IfOperStatusUp,
		Addresses:   []string{},
		Gateways:    []string{},
		MTU:         row.Mtu,
		Speed:       row.TransmitLinkSpeed,
		IPv4Metric:  row.Ipv4Metric,
		IPv6Metric:  row.Ipv6Metric,
	}
	if a.Index == 0 {
		a.Index = a.IPv6Index
	}
	if n := row.PhysicalAddressLength; n > 0 && n <= uint32(len(row.PhysicalAddress)) {
		a.MAC = net.HardwareAddr(row.PhysicalAddress[:n]).String()
	}
	// Windows can signal an unknown MTU or link speed with all bits set.
	if a.MTU == math.MaxUint32 {
		a.MTU = 0
	}
	if a.Speed == 0 || a.Speed == math.MaxUint64 {
		a.Speed = row.ReceiveLinkSpeed
	}
	if a.Speed == math.MaxUint64 {
		a.Speed = 0
	}

	for u := row.FirstUnicastAddress; u != nil; u = u.Next {
		if ip, ok := netip.AddrFromSlice(u.Address.IP()); ok {
			p := netip.PrefixFrom(ip, int(u.OnLinkPrefixLength))
			if p.IsValid() {
				a.Addresses = append(a.Addresses, p.String())
			}
		}
	}
	for g := row.FirstGatewayAddress; g != nil; g = g.Next {
		if ip, ok := netip.AddrFromSlice(g.Address.IP()); ok && !ip.IsUnspecified() {
			a.Gateways = append(a.Gateways, ip.String())
		}
	}
	return a
}
