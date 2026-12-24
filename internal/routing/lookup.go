package routing

import (
	"context"
	"net/netip"
	"regexp"
	"strings"
	"time"
)

var hostLabel = regexp.MustCompile("^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$")

func hostname(text string) bool {
	host := strings.TrimSuffix(text, ".")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if len(host) > 253 || !strings.Contains(host, ".") {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !hostLabel.MatchString(label) {
			return false
		}
	}
	// Reject malformed dotted IPv4 addresses before attempting DNS.
	last := host[strings.LastIndexByte(host, '.')+1:]
	return strings.Trim(last, "0123456789") != ""
}

func (s *Service) Lookup(text string) (LookupResult, error) {
	return s.LookupContext(context.Background(), text)
}

// Resolve only when requested. Keep DNS outside the table lock, use the
// resolver's order and report the exact address used for GetBestRoute2.
func (s *Service) LookupContext(ctx context.Context, text string) (LookupResult, error) {
	text = strings.TrimSpace(text)
	ip, _, err := parseIP(text)
	if err == nil {
		return s.lookupIP(ip)
	}
	if !hostname(text) {
		if strings.Contains(text, ":") {
			return LookupResult{}, err
		}
		return LookupResult{}, invalid("请输入 IP 或域名，例如 10.20.0.9 或 example.com，无需填写网址路径。")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	addrs, err := s.resolve(ctx, "ip", text)
	if err != nil || len(addrs) == 0 {
		return LookupResult{}, invalid("域名解析失败，请检查域名拼写、网络或 DNS 设置。")
	}
	var result LookupResult
	seen := make(map[netip.Addr]bool)
	var addresses []string
	for _, addr := range addrs {
		addr = addr.Unmap()
		if !addr.IsValid() || seen[addr] {
			continue
		}
		seen[addr] = true
		addresses = append(addresses, addr.String())
		if result.Address == "" {
			result, err = s.lookupIP(addr)
			if err != nil && StatusCode(err) == 500 {
				return LookupResult{}, err
			}
		}
	}
	if result.Address == "" {
		return LookupResult{}, conflict("域名已解析，但 Windows 没有找到可用的路由。")
	}
	result.Addresses = addresses
	return result, nil
}
