package routing

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
)

var (
	ErrElevationCancelled = conflict("已取消 Windows 授权，未更改路由。")
	ErrResultUnknown      = &clientError{http.StatusBadGateway, "未能确认写入结果，请先刷新路由表并核对备份，避免重复提交。"}
)

// NewWithElevation never writes through table. The host supplies a transport
// which launches a fresh helper for each request and verifies its identity.
func NewWithElevation(table Table, interfaces Interfaces, run func([]byte) ([]byte, error)) *Service {
	s := New(table, interfaces)
	s.elevate = run
	return s
}

// The pipe carries one conditional change to one static route. No backup
// file, command, path, session credentials or client-controlled undo record
// can cross this boundary. Undo swaps the two states in the host's memory.
type operation struct {
	Destination    string
	NextHop        string
	InterfaceIndex uint32
	LUID           uint64
	Before, After  *state
}

type receipt struct {
	Status int
	ID     string
	Error  string
}

func decodeMessage(data []byte, dst any) bool {
	// Both ends run the same binary. Require exactly its wire format:
	// a missing metric must never be interpreted as an explicit deletion.
	if json.Unmarshal(data, dst) != nil {
		return false
	}
	encoded, err := json.Marshal(dst)
	return err == nil && bytes.Equal(data, encoded)
}

func (s *Service) requestElevation(r Route, from, to state) (*change, error) {
	request, err := json.Marshal(operation{r.Destination, r.NextHop, r.InterfaceIndex, r.LUID, &from, &to})
	if err != nil {
		return nil, err
	}
	data, err := s.elevate(request)
	if err != nil && !errors.Is(err, ErrResultUnknown) {
		return nil, err
	}
	var reply receipt
	if err == nil && decodeMessage(data, &reply) {
		if reply.Status >= 400 && reply.Status <= 599 && reply.Error != "" && reply.ID == "" {
			if reply.Status == ErrResultUnknown.status {
				s.undo = nil
			}
			return nil, &clientError{reply.Status, reply.Error}
		}
		id, err := hex.DecodeString(reply.ID)
		if reply.Status == http.StatusNoContent && reply.Error == "" && err == nil && len(id) == 16 {
			return describeChange(reply.ID, r, from, to), nil
		}
	}
	// An earlier undo might no longer correspond to the most recent write.
	s.undo = nil
	return nil, ErrResultUnknown
}

// HandleElevated runs only in the helper. Rebuild the route from typed
// parameters and live Windows data. The UI never calls this method directly.
func (s *Service) HandleElevated(data []byte) []byte {
	c, err := s.executeOperation(data)
	var reply receipt
	if err != nil {
		reply.Status, reply.Error = StatusCode(err), err.Error()
	} else {
		reply.Status, reply.ID = http.StatusNoContent, c.ID
	}
	result, _ := json.Marshal(reply)
	return result
}

func (s *Service) executeOperation(data []byte) (*change, error) {
	if !s.interfaces.IsElevated() || s.elevate != nil || s.save == nil {
		return nil, errElevation
	}
	var op operation
	if !decodeMessage(data, &op) || op.LUID == 0 || op.Before == nil || op.After == nil {
		return nil, invalid("未收到完整的路由更改信息。")
	}
	from, to := *op.Before, *op.After
	for _, st := range []state{from, to} {
		if st.Active != nil && *st.Active > maxMetric ||
			st.Persistent != nil && (st.Active == nil || *st.Persistent > 65535) {
			return nil, invalid("路由优先级或保留设置无效。")
		}
	}
	// An edit may change metrics but may not add or remove persistence.
	// Restoring an old configuration can require two different metrics.
	if sameMetric(from.Active, to.Active) ||
		from.Active != nil && to.Active != nil && (from.Persistent == nil) != (to.Persistent == nil) {
		return nil, invalid("不支持此路由更改。")
	}
	r, err := newRoute(CreateRequest{
		Destination: op.Destination, NextHop: op.NextHop, InterfaceIndex: op.InterfaceIndex,
		Metric: cmp.Or(from.Active, to.Active),
	})
	if err != nil {
		return nil, err
	}
	if r.Destination != op.Destination || r.NextHop != op.NextHop {
		return nil, invalid("目标或网关信息不完整，请刷新后重新核对。")
	}
	r.LUID = op.LUID
	if from.Active == nil {
		if err := s.checkAdapter(&r); err != nil {
			return nil, err
		}
	}
	current, err := s.persistent(r)
	if err != nil {
		return nil, err
	}
	if !sameMetric(current, from.Persistent) {
		return nil, conflict("授权期间，重启后保留的配置已变化，请刷新后重新核对。")
	}
	// apply rechecks the live adapter, editability and active metric, then
	// backs up and completes any required rollback before replying.
	return s.apply(r, from, to)
}
