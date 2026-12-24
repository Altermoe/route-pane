package routing

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type UndoInfo struct {
	ID          string `json:"id"`
	Description string `json:"description"`
}

type UndoRequest struct {
	ID string `json:"id"`
}

// Inspect only the selected row. Reading PersistentStore for each row would
// block regular snapshots and make the topology slow to open.
type Retention struct {
	Metric *uint32 `json:"metric"`
}

func (s *Service) Retention(id string) (Retention, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.table.Routes()
	if err != nil {
		return Retention{}, err
	}
	for _, row := range rows {
		if editable(row) && routeID(row) == id {
			m, err := s.persistent(row)
			return Retention{Metric: m}, err
		}
	}
	return Retention{}, errStale
}

// Both stores are keyed by the same prefix, gateway and interface. nil means
// absent, distinct from a route with a metric of zero.
type state struct {
	Active     *uint32 `json:"activeMetric"`
	Persistent *uint32 `json:"persistentMetric"`
}

type change struct {
	UndoInfo
	At     time.Time `json:"time"`
	Route  Route     `json:"route"`
	LUID   uint64    `json:"interfaceLuid,string"`
	Before state     `json:"before"`
	After  state     `json:"after"`
}

// File backups are for inspection only. Never accept a client-supplied path
// or replay a file from outside the privileged process.
func NewWithBackups(table Table, interfaces Interfaces) *Service {
	s := New(table, interfaces)
	s.save = func(c *change) error {
		dir, err := os.UserCacheDir()
		if err != nil {
			return err
		}
		return saveBackup(filepath.Join(dir, "RoutePane", "Backups"), c)
	}
	return s
}

func saveBackup(dir string, c *change) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	name := c.At.Format("20060102-150405") + "-" + c.ID + ".json"
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err = enc.Encode(c); err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// The underlying filesystem error may contain the administrator's profile
// path. Keep it available locally without returning that path to the UI.
type backupError struct{ cause error }

func (e *backupError) Unwrap() error { return e.cause }
func (*backupError) Error() string {
	return "无法保存备份，未更改路由。请管理员检查备份目录权限和可用空间。"
}

func sameMetric(a, b *uint32) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func (s *Service) persistent(r Route) (*uint32, error) {
	if t, ok := s.table.(PersistentTable); ok {
		m, err := t.PersistentMetric(r)
		if err != nil {
			return nil, fmt.Errorf("未能确认重启后保留的配置，操作已停止。%w", err)
		}
		return m, nil
	}
	return nil, nil
}

func (s *Service) commit(r Route, from, to *uint32, retain bool) error {
	previous, err := s.persistent(r)
	if err != nil {
		return err
	}
	if from == nil && previous != nil {
		return conflict("重启后保留的配置中已有相同路由，请先核对该配置。")
	}
	next := state{Active: to}
	if retain || previous != nil {
		next.Persistent = to
	}
	if next.Persistent != nil && *next.Persistent > 65535 {
		return invalid("需要重启后保留的路由，优先级请填 0 到 65535。")
	}
	c, err := s.apply(r, state{Active: from, Persistent: previous}, next)
	if err == nil {
		s.undo = c
	}
	return err
}

func (s *Service) Undo(req UndoRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.elevate == nil && !s.interfaces.IsElevated() {
		return errElevation
	}
	c := s.undo
	if c == nil || req.ID != c.ID {
		return conflict("上次操作已变化或已撤销，请刷新。")
	}
	current, err := s.persistent(c.Route)
	if err != nil {
		return err
	}
	if !sameMetric(current, c.After.Persistent) {
		return conflict("重启后保留的配置已被其他程序更改，已停止撤销。")
	}
	if _, err = s.apply(c.Route, c.After, c.Before); err != nil {
		return err
	}
	s.undo = nil
	return nil
}

// Check both the active row and adapter identity again after slow store reads.
// In particular never restore a deleted route onto a reused Windows ifIndex.
func (s *Service) active(r Route) (*Route, error) {
	adapters, err := s.interfaces.List()
	if err != nil {
		return nil, err
	}
	if nic := adapterFor(adapters, r); nic == nil || !nic.Up {
		return nil, conflict("原网卡已断开或发生变化，请重新核对。")
	}
	rows, err := s.table.Routes()
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.Destination == r.Destination && row.NextHop == r.NextHop && row.InterfaceIndex == r.InterfaceIndex {
			if row.LUID != r.LUID || !editable(row) {
				return nil, errStale
			}
			return &row, nil
		}
	}
	return nil, nil
}

func hasMetric(row *Route, value *uint32) bool {
	return row == nil && value == nil || row != nil && value != nil && row.Metric == *value
}

func describeChange(id string, r Route, from, to state) *change {
	action := "修改优先级"
	if to.Active == nil {
		action = "删除路由"
	} else if from.Active == nil {
		action = "添加路由"
	}
	path := "直接相连"
	if r.NextHop != "::" && r.NextHop != "0.0.0.0" {
		path = "网关 " + r.NextHop
	}
	desc := fmt.Sprintf("%s %s（网卡 #%d，%s）", action, r.Destination, r.InterfaceIndex, path)
	if from.Active != nil && to.Active != nil {
		desc += fmt.Sprintf(" · 优先级 %d → %d", *from.Active, *to.Active)
	} else if from.Active != nil {
		desc += fmt.Sprintf(" · 原优先级 %d", *from.Active)
	} else if to.Active != nil {
		desc += fmt.Sprintf(" · 优先级 %d", *to.Active)
	}
	if from.Persistent != nil || to.Persistent != nil {
		desc += " · 涉及重启后保留的配置"
	}
	c := &change{
		UndoInfo: UndoInfo{ID: id, Description: desc},
		At:       time.Now(), Route: r, LUID: r.LUID, Before: from, After: to,
	}
	c.Route.ID, c.Route.Editable = routeID(r), editable(r)
	if from.Active != nil {
		c.Route.Metric = *from.Active
	}
	return c
}

func (s *Service) apply(r Route, from, to state) (*change, error) {
	row, err := s.active(r)
	if err != nil {
		return nil, err
	}
	if !hasMetric(row, from.Active) {
		return nil, errStale
	}
	// Everything above is read-only. Only a concrete, validated change
	// reaches the UAC boundary. Never fall back to a local write on failure.
	if s.elevate != nil {
		return s.requestElevation(r, from, to)
	}
	if !s.interfaces.IsElevated() {
		return nil, errElevation
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return nil, err
	}
	c := describeChange(hex.EncodeToString(id[:]), r, from, to)
	if s.save != nil {
		if err := s.save(c); err != nil {
			return nil, &backupError{err}
		}
	}

	// Some Windows providers mirror a persistent write to the active store.
	// Read back before issuing IP Helper calls, so each change happens once.
	durable := !sameMetric(from.Persistent, to.Persistent)
	if durable {
		t, ok := s.table.(PersistentTable)
		if !ok {
			return nil, invalid("此服务不支持重启后保留。")
		}
		err = t.SetPersistent(r, from.Persistent, to.Persistent, from.Active)
		if err != nil {
			var attempted interface{ Attempted() bool }
			if !errors.As(err, &attempted) || !attempted.Attempted() {
				return nil, err
			}
		}
	}
	if err == nil {
		err = s.syncActive(r, from, to, durable)
	}
	if err == nil {
		return c, nil
	}
	if durable {
		if rollback := s.restore(r, from, to); rollback != nil {
			s.undo = nil
			return nil, &clientError{ErrResultUnknown.status, fmt.Sprintf("更改未完成，无法确认是否已恢复原设置。请核对路由表和备份 %s，避免重复提交。", c.ID)}
		}
	}
	return nil, err
}

// A failed external command may already have updated either store. Revert
// only states attributable to this operation. Never overwrite a third value.
func (s *Service) restore(r Route, from, to state) error {
	m, err := s.persistent(r)
	if err != nil {
		return err
	}
	row, err := s.active(r)
	if err != nil {
		return err
	}
	if !hasMetric(row, from.Active) && !hasMetric(row, to.Active) && !hasMetric(row, to.Persistent) {
		return errStale
	}
	var observed *uint32
	if row != nil {
		observed = &row.Metric
	}
	if !sameMetric(m, from.Persistent) {
		if !sameMetric(m, to.Persistent) {
			return errStale
		}
		if err := s.table.(PersistentTable).SetPersistent(r, m, from.Persistent, observed); err != nil {
			return err
		}
	}
	return s.syncActive(r, state{Active: observed}, from, true)
}

func (s *Service) syncActive(r Route, from, to state, mirrored bool) error {
	row, err := s.active(r)
	if err != nil {
		return err
	}
	if mirrored && hasMetric(row, to.Active) {
		return nil
	}
	if !hasMetric(row, from.Active) && !(mirrored && hasMetric(row, to.Persistent)) {
		return errStale
	}
	switch {
	case row == nil:
		r.Metric = *to.Active
		r.ID, r.Editable, r.InterfaceMetric = "", false, 0
		return writeError(s.table.Create(r))
	case to.Active == nil:
		return writeError(s.table.Delete(*row))
	default:
		return writeError(s.table.SetMetric(*row, *to.Active))
	}
}
