package routing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

// Windows nldef.h, NL_ROUTE_PROTOCOL, NL_ROUTE_ORIGIN and NL_MAX_METRIC_COMPONENT.
const (
	netMgmt   = 3
	manual    = 0
	maxMetric = 1<<31 - 1
)

// Win32 codes returned by IP Helper. Define them here so service tests also
// run on hosts where the Windows SDK and native bindings are unavailable.
const (
	winFileNotFound        syscall.Errno = 2
	winAccessDenied        syscall.Errno = 5
	winInvalidParameter    syscall.Errno = 87
	winAlreadyExists       syscall.Errno = 183
	winNotFound            syscall.Errno = 1168
	winNetworkUnreachable  syscall.Errno = 1231
	winHostUnreachable     syscall.Errno = 1232
	winObjectAlreadyExists syscall.Errno = 5010
)

type Service struct {
	table      Table
	interfaces Interfaces
	mu         sync.RWMutex
	undo       *change
	save       func(*change) error
	elevate    func([]byte) ([]byte, error)
	resolve    func(context.Context, string, string) ([]netip.Addr, error)
}

func New(table Table, interfaces Interfaces) *Service {
	return &Service{table: table, interfaces: interfaces, resolve: net.DefaultResolver.LookupNetIP}
}

type clientError struct {
	status int
	text   string
}

func (e *clientError) Error() string { return e.text }

func StatusCode(err error) int {
	var e *clientError
	if errors.As(err, &e) {
		return e.status
	}
	return http.StatusInternalServerError
}

func invalid(message string) error  { return &clientError{http.StatusBadRequest, message} }
func conflict(message string) error { return &clientError{http.StatusConflict, message} }

var (
	errElevation = &clientError{http.StatusForbidden, "Windows 未授予更改路由的权限，请确认账户有管理员权限。"}
	errStale     = conflict("路由已发生变化，请刷新路由表后重试。")
	errDuplicate = conflict("这张网卡已存在相同目标和网关的路由，请在详情中查看或修改。")
)

func writeError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, winAccessDenied):
		return errElevation
	case errors.Is(err, winInvalidParameter):
		return invalid("Windows 拒绝了路由参数，请检查目标、网关和网卡。")
	case errors.Is(err, winFileNotFound), errors.Is(err, winNotFound):
		return errStale
	case errors.Is(err, winObjectAlreadyExists), errors.Is(err, winAlreadyExists):
		return errDuplicate
	}
	return fmt.Errorf("Windows 路由操作失败：%w", err)
}

// Bind a client row to the Windows route key, including LUID so a reused
// interface index cannot redirect a stale edit. Metrics are checked separately.
func routeID(r Route) string {
	key := fmt.Sprintf("%d|%d|%s|%s", r.LUID, r.InterfaceIndex, r.Destination, r.NextHop)
	digest := sha256.Sum256([]byte(key))
	return hex.EncodeToString(digest[:16])
}

func editable(r Route) bool {
	return r.Protocol == netMgmt && r.Origin == manual && !r.Loopback
}

func (r Route) isIPv6() bool { return strings.Contains(r.Destination, ":") }

func adapterFor(adapters []Adapter, r Route) *Adapter {
	v6 := r.isIPv6()
	for i := range adapters {
		a := &adapters[i]
		index := a.Index
		if v6 {
			index = a.IPv6Index
		}
		if index == r.InterfaceIndex && index != 0 && (r.LUID == 0 || a.LUID == r.LUID) {
			return a
		}
	}
	return nil
}

func decorate(r *Route, adapters []Adapter) {
	r.ID = routeID(*r)
	r.Editable = editable(*r)
	if a := adapterFor(adapters, *r); a != nil {
		r.InterfaceMetric = a.IPv4Metric
		if r.isIPv6() {
			r.InterfaceMetric = a.IPv6Metric
		}
	}
}

func (s *Service) Snapshot() (Snapshot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	adapters, err := s.interfaces.List()
	if err != nil {
		return Snapshot{}, fmt.Errorf("无法读取网络接口：%w", err)
	}
	routes, err := s.table.Routes()
	if err != nil {
		return Snapshot{}, fmt.Errorf("无法读取路由表：%w", err)
	}
	out := Snapshot{Routes: make([]Route, len(routes)), Adapters: adapters, Elevated: s.interfaces.IsElevated()}
	if (out.Elevated || s.elevate != nil) && s.undo != nil {
		info := s.undo.UndoInfo
		out.Undo = &info
	}
	if out.Adapters == nil {
		out.Adapters = []Adapter{}
	}
	for i, r := range routes {
		decorate(&r, adapters)
		out.Routes[i] = r
	}
	return out, nil
}

func validateMetric(metric *uint32) error {
	if metric == nil || *metric > maxMetric {
		return invalid("优先级必须是 0 到 2147483647 之间的整数。")
	}
	return nil
}

// Accept only IP literals. A Windows IPv6 scope, when present, is an interface index.
func parseIP(text string) (netip.Addr, uint32, error) {
	ip, err := netip.ParseAddr(strings.TrimSpace(text))
	if err != nil || ip.Is4In6() {
		return netip.Addr{}, 0, invalid("请输入有效的 IPv4 或 IPv6 地址。")
	}
	if ip.Zone() == "" {
		return ip, 0, nil
	}
	index, err := strconv.ParseUint(ip.Zone(), 10, 32)
	if err != nil || index == 0 {
		return netip.Addr{}, 0, invalid("IPv6 区域标识必须是正整数接口索引。")
	}
	return ip, uint32(index), nil
}

func newRoute(req CreateRequest) (Route, error) {
	if err := validateMetric(req.Metric); err != nil {
		return Route{}, err
	}
	if req.InterfaceIndex == 0 {
		return Route{}, invalid("请选择网络接口。")
	}
	text := strings.TrimSpace(req.Destination)
	if addr, err := netip.ParseAddr(text); err == nil && addr.Zone() == "" {
		text = netip.PrefixFrom(addr, addr.BitLen()).String()
	}
	prefix, err := netip.ParsePrefix(text)
	if err != nil || prefix.Addr().Is4In6() {
		return Route{}, invalid("请输入有效的 IP 或网段，例如 192.168.10.5 或 192.168.10.0/24。")
	}
	if prefix != prefix.Masked() {
		return Route{}, invalid("目标地址包含主机位，请改用 " + prefix.Masked().String() + "。")
	}
	hop := netip.IPv4Unspecified()
	if prefix.Addr().Is6() {
		hop = netip.IPv6Unspecified()
	}
	if strings.TrimSpace(req.NextHop) != "" {
		ip, zone, err := parseIP(req.NextHop)
		if err != nil {
			return Route{}, err
		}
		if zone != 0 && zone != req.InterfaceIndex {
			return Route{}, invalid("网关的 IPv6 区域标识与所选网卡不匹配。")
		}
		if ip.Is4() != prefix.Addr().Is4() {
			return Route{}, invalid("网关与目标必须使用相同的 IP 版本。")
		}
		hop = ip.WithZone("")
		if !hop.IsUnspecified() && !hop.IsGlobalUnicast() && !hop.IsLinkLocalUnicast() {
			return Route{}, invalid("网关应为单播地址，直接相连时请留空。")
		}
	}
	return Route{
		Destination: prefix.String(), NextHop: hop.String(), InterfaceIndex: req.InterfaceIndex,
		Metric: *req.Metric, Protocol: netMgmt, Origin: manual,
	}, nil
}

func (s *Service) Create(req CreateRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.elevate == nil && !s.interfaces.IsElevated() {
		return errElevation
	}
	r, err := newRoute(req)
	if err != nil {
		return err
	}
	if err := s.checkAdapter(&r); err != nil {
		return err
	}
	routes, err := s.table.Routes()
	if err != nil {
		return fmt.Errorf("无法读取路由表：%w", err)
	}
	for _, existing := range routes {
		if existing.Destination == r.Destination && existing.NextHop == r.NextHop && existing.InterfaceIndex == r.InterfaceIndex {
			return errDuplicate
		}
	}
	return s.commit(r, nil, &r.Metric, req.Persistent)
}

// The first check binds the adapter. A subsequent check with a nonzero
// LUID must find that same adapter, even if Windows has reused its index.
func (s *Service) checkAdapter(r *Route) error {
	adapters, err := s.interfaces.List()
	if err != nil {
		return fmt.Errorf("无法读取网络接口：%w", err)
	}
	a := adapterFor(adapters, *r)
	if a == nil || !a.Up {
		return conflict("所选接口不存在或未连接，请刷新后重新选择。")
	}
	hasAddress := false
	for _, cidr := range a.Addresses {
		address, err := netip.ParsePrefix(cidr)
		if err == nil && address.Addr().Is6() == r.isIPv6() {
			if address.Addr().String() == r.NextHop {
				return invalid("网关不能是本机网卡地址，直接相连时请留空。")
			}
			hasAddress = true
		}
	}
	if !hasAddress {
		return conflict("所选接口没有对应 IP 版本的地址。")
	}
	r.LUID = a.LUID
	return nil
}

// Always resolve the current row under the write lock. Client-supplied row
// attributes must never determine editability or be written back to the OS.
func (s *Service) current(req ChangeRequest) (Route, error) {
	if s.elevate == nil && !s.interfaces.IsElevated() {
		return Route{}, errElevation
	}
	if req.ID == "" || req.ExpectedMetric == nil {
		return Route{}, invalid("缺少路由标识或原优先级。")
	}
	routes, err := s.table.Routes()
	if err != nil {
		return Route{}, fmt.Errorf("无法读取路由表：%w", err)
	}
	for _, r := range routes {
		if routeID(r) != req.ID {
			continue
		}
		if !editable(r) {
			return Route{}, &clientError{http.StatusForbidden, "仅允许修改手动配置的静态路由。"}
		}
		if r.Metric != *req.ExpectedMetric {
			return Route{}, errStale
		}
		return r, nil
	}
	return Route{}, errStale
}

func (s *Service) Update(req ChangeRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.current(req)
	if err != nil {
		return err
	}
	if err := validateMetric(req.Metric); err != nil {
		return err
	}
	if *req.Metric == r.Metric {
		return nil
	}
	return s.commit(r, &r.Metric, req.Metric, false)
}

func (s *Service) Delete(req ChangeRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.current(req)
	if err != nil {
		return err
	}
	return s.commit(r, &r.Metric, nil, false)
}

func (s *Service) lookupIP(ip netip.Addr) (LookupResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, source, err := s.table.BestRoute(ip)
	if err != nil {
		switch {
		case errors.Is(err, winFileNotFound):
			return LookupResult{}, invalid("指定的网络接口不存在，请检查 IPv6 区域标识。")
		case errors.Is(err, winNotFound), errors.Is(err, winNetworkUnreachable), errors.Is(err, winHostUnreachable):
			return LookupResult{}, conflict("Windows 未找到可到达该地址的路由。")
		case errors.Is(err, winInvalidParameter):
			return LookupResult{}, invalid("Windows 无法解析该目标，请检查地址和接口索引。")
		}
		return LookupResult{}, fmt.Errorf("查询最佳路由失败：%w", err)
	}
	adapters, err := s.interfaces.List()
	if err != nil {
		return LookupResult{}, fmt.Errorf("无法读取网络接口：%w", err)
	}
	decorate(&r, adapters)
	return LookupResult{Route: r, Source: source.String(), Address: ip.String()}, nil
}
