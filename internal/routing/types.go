// Package routing models the local Windows active routing table.
package routing

import "net/netip"

type Route struct {
	ID              string `json:"id"`
	Destination     string `json:"destination"` // normalized CIDR
	NextHop         string `json:"nextHop"`     // 0.0.0.0 or :: when on-link
	InterfaceIndex  uint32 `json:"interfaceIndex"`
	LUID            uint64 `json:"-"`
	Metric          uint32 `json:"metric"`
	InterfaceMetric uint32 `json:"interfaceMetric"`
	Protocol        uint32 `json:"protocol"`
	Origin          uint32 `json:"origin"`
	Loopback        bool   `json:"loopback"`
	Editable        bool   `json:"editable"`
}

type Adapter struct {
	Index       uint32   `json:"index"`
	IPv6Index   uint32   `json:"ipv6Index"`
	LUID        uint64   `json:"-"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Type        uint32   `json:"type"` // IANA ifType
	Up          bool     `json:"up"`
	Addresses   []string `json:"addresses"` // CIDRs preserving host bits, no zone
	Gateways    []string `json:"gateways"`
	MAC         string   `json:"mac"`
	MTU         uint32   `json:"mtu"`
	Speed       uint64   `json:"speed"` // bps
	IPv4Metric  uint32   `json:"ipv4Metric"`
	IPv6Metric  uint32   `json:"ipv6Metric"`
}

type Snapshot struct {
	Routes   []Route   `json:"routes"`
	Adapters []Adapter `json:"adapters"`
	Elevated bool      `json:"elevated"`
	Undo     *UndoInfo `json:"undo,omitempty"`
}

type CreateRequest struct {
	Destination    string  `json:"destination"`
	NextHop        string  `json:"nextHop"`
	InterfaceIndex uint32  `json:"interfaceIndex"`
	Metric         *uint32 `json:"metric"`
	Persistent     bool    `json:"persistent"`
}

type ChangeRequest struct {
	ID             string  `json:"id"`
	ExpectedMetric *uint32 `json:"expectedMetric"`
	Metric         *uint32 `json:"metric,omitempty"`
}

type LookupResult struct {
	Address   string   `json:"address"`
	Addresses []string `json:"addresses,omitempty"`
	Route     Route    `json:"route"`
	Source    string   `json:"source"`
}

// A nil metric represents an absent record in the persistent policy store.
type PersistentTable interface {
	PersistentMetric(Route) (*uint32, error)
	SetPersistent(route Route, before, after, expectedActive *uint32) error
}

type Table interface {
	Routes() ([]Route, error)
	Create(Route) error
	SetMetric(Route, uint32) error
	Delete(Route) error
	BestRoute(netip.Addr) (Route, netip.Addr, error)
}
type Interfaces interface {
	List() ([]Adapter, error)
	IsElevated() bool
}
