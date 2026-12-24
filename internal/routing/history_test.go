package routing

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Model one route in two independent stores. A provider may apply a durable
// write to both stores, including on a command that ultimately reports failure.
type historySystem struct {
	*fakeSystem
	key              Route
	durable          *uint32
	mirror           bool
	policyWrites     int
	readErr          error
	activeErr        error
	beforeWrite      func()
	afterPolicyWrite func() error
}

func historyFixture(initial state, mirror bool) (*Service, *historySystem) {
	_, f := fixture()
	h := &historySystem{fakeSystem: f, key: f.routes[0], durable: initial.Persistent, mirror: mirror}
	h.setActive(initial.Active)
	return New(h, h), h
}

func (h *historySystem) setActive(m *uint32) {
	h.routes = nil
	if m != nil {
		r := h.key
		r.Metric = *m
		h.routes = []Route{r}
	}
}

func (h *historySystem) currentState() state {
	s := state{Persistent: h.durable}
	if len(h.routes) > 0 {
		s.Active = metric(h.routes[0].Metric)
	}
	return s
}

func (h *historySystem) PersistentMetric(r Route) (*uint32, error) {
	if routeID(r) != routeID(h.key) {
		return nil, errors.New("wrong policy key")
	}
	return h.durable, h.readErr
}

func (h *historySystem) SetPersistent(r Route, before, after, active *uint32) error {
	if routeID(r) != routeID(h.key) || !reflect.DeepEqual(h.currentState(), state{active, before}) {
		return errors.New("persistent write used stale state or wrong key")
	}
	if h.beforeWrite != nil {
		h.beforeWrite()
	}
	h.policyWrites++
	h.durable = after
	if h.mirror {
		h.setActive(after)
	}
	if h.afterPolicyWrite != nil {
		fn := h.afterPolicyWrite
		h.afterPolicyWrite = nil
		return fn()
	}
	return nil
}

func (h *historySystem) activeWrite(r Route, from, to *uint32) error {
	if routeID(r) != routeID(h.key) || !reflect.DeepEqual(h.currentState().Active, from) {
		return errors.New("duplicate active write or wrong key")
	}
	if h.beforeWrite != nil {
		h.beforeWrite()
	}
	h.writes++
	if h.activeErr != nil {
		err := h.activeErr
		h.activeErr = nil
		return err
	}
	h.setActive(to)
	return nil
}

func (h *historySystem) Create(r Route) error { return h.activeWrite(r, nil, &r.Metric) }
func (h *historySystem) Delete(r Route) error { return h.activeWrite(r, &r.Metric, nil) }
func (h *historySystem) SetMetric(r Route, m uint32) error {
	return h.activeWrite(r, &r.Metric, &m)
}

func (h *historySystem) change(s *Service, to state) error {
	if len(h.routes) == 0 {
		return s.Create(CreateRequest{Destination: h.key.Destination, NextHop: h.key.NextHop,
			InterfaceIndex: h.key.InterfaceIndex, Metric: to.Active, Persistent: to.Persistent != nil})
	}
	req := ChangeRequest{ID: routeID(h.key), ExpectedMetric: metric(h.routes[0].Metric), Metric: to.Active}
	if to.Active == nil {
		return s.Delete(req)
	}
	return s.Update(req)
}

func checkHistoryState(t *testing.T, h *historySystem, want state, activeWrites, policyWrites int) {
	t.Helper()
	if got := h.currentState(); !reflect.DeepEqual(got, want) {
		a, _ := json.Marshal(got)
		b, _ := json.Marshal(want)
		t.Errorf("stores = %s, want %s", a, b)
	}
	if h.writes != activeWrites || h.policyWrites != policyWrites {
		t.Errorf("active/persistent writes = %d/%d, want %d/%d", h.writes, h.policyWrites, activeWrites, policyWrites)
	}
}

func undoID(t *testing.T, s *Service) string {
	t.Helper()
	view, err := s.Snapshot()
	if err != nil || view.Undo == nil || view.Undo.ID == "" || view.Undo.Description == "" {
		t.Fatalf("missing undo information: %+v, %v", view.Undo, err)
	}
	return view.Undo.ID
}

func TestHistoryUndoRoundTrips(t *testing.T) {
	temporary := state{Active: metric(0)}
	old := state{Active: metric(5), Persistent: metric(9)} // stores need not match
	next := state{Active: metric(0), Persistent: metric(0)}
	for _, tc := range []struct {
		name                       string
		from, to                   state
		mirror                     bool
		activeWrites, policyWrites int
	}{
		{"temporary add", state{}, temporary, false, 2, 0},
		{"temporary edit", temporary, state{Active: metric(7)}, false, 2, 0},
		{"temporary delete", temporary, state{}, false, 2, 0},
		{"persistent add", state{}, next, false, 2, 2},
		{"persistent edit", old, next, false, 2, 2},
		{"persistent delete", old, state{}, false, 2, 2},
		{"mirrored add", state{}, next, true, 0, 2},
		// Undo must restore the distinct original active metric after mirroring.
		{"mirrored edit", old, next, true, 1, 2},
		{"mirrored delete", old, state{}, true, 1, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, h := historyFixture(tc.from, tc.mirror)
			if err := h.change(s, tc.to); err != nil {
				t.Fatal(err)
			}
			checkHistoryState(t, h, tc.to, tc.activeWrites/2, tc.policyWrites/2)
			req := UndoRequest{ID: undoID(t, s)}
			if err := s.Undo(req); err != nil {
				t.Fatal(err)
			}
			requireStatus(t, s.Undo(req), 409)
			checkHistoryState(t, h, tc.from, tc.activeWrites, tc.policyWrites)
			if snap, err := s.Snapshot(); err != nil || snap.Undo != nil {
				t.Fatalf("undo must be consumed once: %+v, %v", snap.Undo, err)
			}
		})
	}
}

func TestHistoryBacksUpBeforeFirstWriteAndUndo(t *testing.T) {
	from := state{Active: metric(5), Persistent: metric(11)}
	to := state{Active: metric(0), Persistent: metric(0)}
	s, h := historyFixture(from, true)
	dir := filepath.Join(t.TempDir(), "Backups")
	s.save = func(c *change) error { return saveBackup(dir, c) }
	var id string
	checkBackup := func(wantBefore, wantAfter state, count int) {
		t.Helper()
		files, err := os.ReadDir(dir)
		if err != nil || len(files) != count {
			t.Fatalf("expected %d backup(s) before write: %v, %v", count, files, err)
		}
		for _, file := range files {
			if id != "" && strings.Contains(file.Name(), id) {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, file.Name()))
			var c change
			if err != nil || json.Unmarshal(raw, &c) != nil || c.ID == "" || c.At.IsZero() ||
				!strings.Contains(file.Name(), c.ID) || c.LUID != h.key.LUID ||
				c.Route.Destination != h.key.Destination || c.Route.NextHop != h.key.NextHop ||
				c.Route.InterfaceIndex != h.key.InterfaceIndex || !reflect.DeepEqual(c.Before, wantBefore) ||
				!reflect.DeepEqual(c.After, wantAfter) || !reflect.DeepEqual(h.currentState(), wantBefore) {
				t.Fatalf("incorrect or incomplete backup before write: %s, %v", raw, err)
			}
			if err := saveBackup(dir, &c); !errors.Is(err, os.ErrExist) {
				t.Fatalf("existing backup was not protected: %v", err)
			}
			id = c.ID
			h.beforeWrite = nil
			return
		}
		t.Fatal("missing new backup")
	}
	h.beforeWrite = func() { checkBackup(from, to, 1) }
	if err := h.change(s, to); err != nil || id == "" || id != undoID(t, s) {
		t.Fatalf("backup ID and undo do not match: %q %v", id, err)
	}
	first := id
	h.beforeWrite = func() { checkBackup(to, from, 2) }
	if err := s.Undo(UndoRequest{ID: first}); err != nil || id == first {
		t.Fatalf("undo did not create a second backup: %v", err)
	}
	checkHistoryState(t, h, from, 1, 2)
}

func TestHistoryFailedBackupBlocksWrites(t *testing.T) {
	s, h := historyFixture(state{}, false)
	target := state{Active: metric(5), Persistent: metric(5)}
	failure := errors.New("cannot save backup")
	fail := func(*change) error { return failure }
	s.save = fail
	if err := h.change(s, target); !errors.Is(err, failure) || s.undo != nil {
		t.Fatalf("failed backup must block create: %v", err)
	}
	checkHistoryState(t, h, state{}, 0, 0)
	s.save = nil
	if err := h.change(s, target); err != nil {
		t.Fatal(err)
	}
	id := undoID(t, s)
	s.save = fail
	if err := s.Undo(UndoRequest{ID: id}); !errors.Is(err, failure) || id != undoID(t, s) {
		t.Fatalf("backup failure must not consume undo: %v", err)
	}
	checkHistoryState(t, h, target, 1, 1)
}

func TestHistoryStaleUndo(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*historySystem)
		status int
	}{
		{"external edit", func(h *historySystem) { h.routes[0].Metric++ }, 409},
		{"external delete", func(h *historySystem) { h.routes = nil }, 409},
		{"changed protocol", func(h *historySystem) { h.routes[0].Protocol = 19 }, 409},
		{"persistent edit", func(h *historySystem) { h.durable = metric(14) }, 409},
		{"persistent delete", func(h *historySystem) { h.durable = nil }, 409},
		{"reused interface", func(h *historySystem) { h.adapters[0].LUID++ }, 409},
		{"disconnected", func(h *historySystem) { h.adapters[0].Up = false }, 409},
		{"missing elevation", func(h *historySystem) { h.admin = false }, 403},
		{"unreadable store", func(h *historySystem) { h.readErr = errors.New("read failed") }, 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, h := historyFixture(state{}, false)
			if err := h.change(s, state{metric(5), metric(5)}); err != nil {
				t.Fatal(err)
			}
			req := UndoRequest{ID: undoID(t, s)}
			tc.change(h)
			want := h.currentState()
			requireStatus(t, s.Undo(req), tc.status)
			checkHistoryState(t, h, want, 1, 1)
			if !h.admin {
				if snap, err := s.Snapshot(); err != nil || snap.Undo != nil {
					t.Fatalf("read-only snapshot exposed undo: %+v, %v", snap.Undo, err)
				}
			}
		})
	}
}

func TestHistoryOnlyLatestChangeCanBeUndone(t *testing.T) {
	s, h := historyFixture(state{}, false)
	if err := h.change(s, state{Active: metric(5)}); err != nil {
		t.Fatal(err)
	}
	old := undoID(t, s)
	if err := h.change(s, state{}); err != nil {
		t.Fatal(err)
	}
	latest := undoID(t, s)
	requireStatus(t, s.Undo(UndoRequest{ID: old}), 409)
	h.adapters[0].LUID++ // Deleted route must not be restored on a different adapter.
	requireStatus(t, s.Undo(UndoRequest{ID: latest}), 409)
	checkHistoryState(t, h, state{}, 2, 0)
}

func TestHistoryPersistentPreconditions(t *testing.T) {
	for _, tc := range []struct {
		name     string
		from, to state
		readErr  error
		status   int
	}{
		{"existing policy only", state{Persistent: metric(1)}, state{metric(3), metric(3)}, nil, 409},
		{"out of range add", state{}, state{metric(65536), metric(65536)}, nil, 400},
		{"out of range edit", state{metric(7), metric(2)}, state{metric(65536), metric(65536)}, nil, 400},
		{"failed read", state{metric(7), metric(2)}, state{}, errors.New("unable to verify policy"), 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, h := historyFixture(tc.from, true)
			h.readErr = tc.readErr
			requireStatus(t, h.change(s, tc.to), tc.status)
			checkHistoryState(t, h, tc.from, 0, 0)
			if s.undo != nil {
				t.Fatal("rejected change exposed undo")
			}
		})
	}
}

type failedPolicyWrite struct{}

func (failedPolicyWrite) Error() string   { return "policy command failed after write" }
func (failedPolicyWrite) Attempted() bool { return true }

func TestHistoryCompensation(t *testing.T) {
	old := state{Active: metric(3), Persistent: metric(8)}
	next := state{Active: metric(6), Persistent: metric(6)}
	for _, tc := range []struct {
		name         string
		from, to     state
		mirror       bool
		failActive   bool
		activeWrites int
	}{
		{"active add failed", state{}, next, false, true, 1},
		{"active update failed", old, next, false, true, 1},
		{"active delete failed", old, state{}, false, true, 1},
		{"policy wrote before error", old, next, false, false, 0},
		{"mirrored add before error", state{}, next, true, false, 0},
		{"mirrored edit before error", old, next, true, false, 1},
		{"mirrored delete before error", old, state{}, true, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, h := historyFixture(tc.from, tc.mirror)
			if tc.failActive {
				h.activeErr = errors.New("active write failed")
			} else {
				h.afterPolicyWrite = func() error { return failedPolicyWrite{} }
			}
			if err := h.change(s, tc.to); err == nil || s.undo != nil {
				t.Fatalf("failed write reported success or exposed undo: %v", err)
			}
			checkHistoryState(t, h, tc.from, tc.activeWrites, 2)
		})
	}
}

func TestHistoryCompensationPreservesExternalChanges(t *testing.T) {
	for _, externalStore := range []string{"active", "persistent"} {
		t.Run(externalStore, func(t *testing.T) {
			s, h := historyFixture(state{}, true)
			want := state{metric(4), metric(4)}
			h.afterPolicyWrite = func() error {
				if externalStore == "active" {
					h.setActive(metric(19))
					want.Active = metric(19)
				} else {
					h.durable = metric(19)
					want.Persistent = metric(19)
				}
				return failedPolicyWrite{}
			}
			var backup string
			s.save = func(c *change) error { backup = c.ID; return nil }
			err := h.change(s, state{metric(4), metric(4)})
			if err == nil || backup == "" || !strings.Contains(err.Error(), backup) {
				t.Fatalf("expected recovery guidance referencing backup: %v", err)
			}
			checkHistoryState(t, h, want, 0, 1)
		})
	}
}

func TestHistoryCompensationAfterAsymmetricMirroring(t *testing.T) {
	// Undoing a deletion may require two writes to recover distinct metrics.
	// Simulate a provider that mirrors add but not delete. If the second
	// operation fails, the active row still has the mirrored policy metric.
	s, h := historyFixture(state{metric(3), metric(8)}, false)
	if err := h.change(s, state{}); err != nil {
		t.Fatal(err)
	}
	id := undoID(t, s)
	h.mirror = true
	h.afterPolicyWrite = func() error { h.mirror = false; return nil }
	h.activeErr = errors.New("transient active write failure")
	if err := s.Undo(UndoRequest{ID: id}); err == nil || undoID(t, s) != id {
		t.Fatalf("failed undo should remain retryable: %v", err)
	}
	checkHistoryState(t, h, state{}, 3, 3)
}
