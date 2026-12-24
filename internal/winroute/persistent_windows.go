package winroute

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"routepane/internal/routing"
)

var _ routing.PersistentTable = Table{}

// IP Helper enumerates ActiveStore only. Read typed properties using the
// system NetTCPIP module, never localized netsh text or a user-supplied
// PowerShell expression. PersistentStore can report an unspecified protocol
// (UInt16.MaxValue) for an ordinary NetMgmt static route. Explicitly protect
// other protocols, advertised routes and non-default lifetimes. The service
// separately verifies origin and protocol on the active row.
const readPersistent = `
$ErrorActionPreference = 'Stop'
$env:PSModulePath = "$PSHOME\Modules"
Import-Module "$PSHOME\Modules\NetTCPIP\NetTCPIP.psd1"
foreach ($r in (NetTCPIP\Get-NetRoute -PolicyStore PersistentStore)) {
    $p = $r.CimInstanceProperties
    if ($p['Store'].Value -ne 0) { throw 'Unexpected policy store' }
    $safe = $p['Protocol'].Value -in 3,65535 -and $p['Publish'].Value -eq 0 -and
        $r.PreferredLifetime -eq [timespan]::MaxValue -and $r.ValidLifetime -eq [timespan]::MaxValue
    [Console]::WriteLine("$($r.DestinationPrefix) $($r.InterfaceIndex) $($r.NextHop) $($r.RouteMetric) $safe")
}
[Console]::WriteLine('done')
`

func systemCommand(program string, args ...string) (string, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(dir, program), args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PSModulePath="+filepath.Join(dir, "WindowsPowerShell", "v1.0", "Modules"))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return string(out), err
}

func (Table) PersistentMetric(route routing.Route) (*uint32, error) {
	out, err := systemCommand(`WindowsPowerShell\v1.0\powershell.exe`,
		"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", readPersistent)
	if err != nil {
		return nil, fmt.Errorf("无法读取 Windows 持久路由，请检查系统 PowerShell 和 NetTCPIP 模块：%w", err)
	}
	return parsePersistent(out, route)
}

func parsePersistent(out string, route routing.Route) (*uint32, error) {
	malformed := errors.New("Windows 返回的持久路由信息不完整，无法确认重启后的配置。")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if lines[len(lines)-1] != "done" {
		return nil, malformed
	}
	var found *uint32
	for _, line := range lines[:len(lines)-1] {
		fields := strings.Fields(line)
		if len(fields) != 5 {
			return nil, malformed
		}
		prefix, err1 := netip.ParsePrefix(fields[0])
		index, err2 := strconv.ParseUint(fields[1], 10, 32)
		hop, err3 := netip.ParseAddr(fields[2])
		metric, err4 := strconv.ParseUint(fields[3], 10, 16)
		safe, err5 := strconv.ParseBool(fields[4])
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil ||
			prefix != prefix.Masked() || prefix.Addr().BitLen() != hop.BitLen() {
			return nil, malformed
		}
		if prefix.String() != route.Destination || uint32(index) != route.InterfaceIndex ||
			hop.WithZone("").String() != route.NextHop {
			continue
		}
		if !safe || found != nil || (hop.Zone() != "" && hop.Zone() != fields[1]) {
			return nil, errors.New("存在重名或采用特殊配置的持久路由，已停止操作以保护原设置。")
		}
		found = new(uint32(metric))
	}
	return found, nil
}

// Specify every part of the key, including the unspecified address for an
// on-link route. An omitted next hop could match a different gateway.
func persistentArgs(route routing.Route, before, after *uint32) ([]string, error) {
	prefix, err := netip.ParsePrefix(route.Destination)
	hop, hopErr := netip.ParseAddr(route.NextHop)
	if err != nil || hopErr != nil || prefix != prefix.Masked() || prefix.Addr().Is4In6() ||
		hop.Is4In6() || hop.Zone() != "" || prefix.Addr().BitLen() != hop.BitLen() ||
		route.LUID == 0 || route.InterfaceIndex == 0 || route.Loopback ||
		route.Protocol != windows.MIB_IPPROTO_NETMGMT || route.Origin != 0 {
		return nil, windows.ERROR_INVALID_PARAMETER
	}
	// MSFT_NetRoute.RouteMetric is UInt16. Never write a value that the
	// policy store reader cannot round-trip.
	if (before != nil && *before > math.MaxUint16) || (after != nil && *after > math.MaxUint16) {
		return nil, errors.New("重启后保留的路由优先级必须在 0 到 65535 之间。")
	}
	family := "ipv4"
	if hop.Is6() {
		family = "ipv6"
	}
	action := "set"
	if before == nil {
		action = "add"
	} else if after == nil {
		action = "delete"
	}
	args := []string{"interface", family, action, "route", "prefix=" + prefix.String(),
		fmt.Sprintf("interface=%d", route.InterfaceIndex), "nexthop=" + hop.String()}
	if after != nil {
		args = append(args, fmt.Sprintf("metric=%d", *after))
	}
	return append(args, "store=persistent"), nil
}

func sameMetric(a, b *uint32) bool {
	return a == b || (a != nil && b != nil && *a == *b)
}

// Distinguish a precondition failure from a possibly partial write. In the
// former case the service must not try to compensate someone else's edit.
type attemptedError struct{ error }

func (attemptedError) Attempted() bool { return true }
func (e attemptedError) Unwrap() error { return e.error }

// netsh uses the interface index. Re-check the LUID and current row after
// the slower policy store read and immediately before running netsh.
func checkActive(route routing.Route, expected *uint32) error {
	nic := windows.MibIfRow2{InterfaceIndex: route.InterfaceIndex}
	if err := windows.GetIfEntry2Ex(windows.MibIfEntryNormalWithoutStatistics, &nic); err != nil {
		return err
	}
	if nic.InterfaceLuid != route.LUID || nic.OperStatus != windows.IfOperStatusUp {
		return windows.ERROR_NOT_FOUND
	}
	if expected != nil {
		route.Metric = *expected
		_, err := currentRow(route)
		return err
	}
	row, err := makeRow(route)
	if err != nil {
		return err
	}
	err = windows.GetIpForwardEntry2(row)
	if errors.Is(err, windows.ERROR_NOT_FOUND) {
		return nil
	}
	if err == nil {
		return windows.ERROR_ALREADY_EXISTS
	}
	return err
}

// Windows may propagate a persistent write into ActiveStore too. The service
// reconciles that store after this operation, including partial failures.
func (t Table) SetPersistent(route routing.Route, before, after, expectedActive *uint32) error {
	return changePersistent(route, before, after, t.PersistentMetric, func(args []string) error {
		if err := checkActive(route, expectedActive); err != nil {
			return fmt.Errorf("当前网卡或路由已变化，请刷新后重试：%w", err)
		}
		if _, err := systemCommand("netsh.exe", args...); err != nil {
			var exitErr *exec.ExitError
			failure := fmt.Errorf("Windows 未能完成持久路由操作：%w", err)
			if errors.As(err, &exitErr) || errors.Is(err, context.DeadlineExceeded) {
				return attemptedError{failure}
			}
			return failure
		}
		return nil
	})
}

func changePersistent(route routing.Route, before, after *uint32,
	read func(routing.Route) (*uint32, error), write func([]string) error) error {
	args, err := persistentArgs(route, before, after)
	if err != nil {
		return err
	}
	current, err := read(route)
	if err != nil {
		return err
	}
	if !sameMetric(current, before) {
		return errors.New("重启后保留的路由配置已变化，请刷新后重试。")
	}
	if sameMetric(before, after) {
		return nil
	}
	if err := write(args); err != nil {
		return err
	}
	current, err = read(route)
	if err != nil {
		return attemptedError{err}
	}
	if !sameMetric(current, after) {
		return attemptedError{errors.New("Windows 保存的持久路由与预期不一致，请检查系统配置。")}
	}
	return nil
}
