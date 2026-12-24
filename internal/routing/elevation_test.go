package routing

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// The two services see the same simulated Windows tables, but only the
// short-lived helper can write. No test here can launch Windows elevation.
type ordinary struct{ *historySystem }

func (ordinary) IsElevated() bool              { return false }
func (ordinary) Create(Route) error            { panic("unprivileged create") }
func (ordinary) SetMetric(Route, uint32) error { panic("unprivileged update") }
func (ordinary) Delete(Route) error            { panic("unprivileged delete") }
func (ordinary) SetPersistent(Route, *uint32, *uint32, *uint32) error {
	panic("unprivileged policy write")
}

func TestOneElevationPerChange(t *testing.T) {
	old, next := state{metric(5), metric(9)}, state{metric(0), metric(0)}
	for _, tc := range []struct {
		name     string
		from, to state
	}{
		{"add", state{}, next},
		{"edit", old, next},
		{"delete", old, state{}},
		{"temporary add", state{}, state{Active: metric(0)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, h := historyFixture(tc.from, true)
			var backups []*change
			var prompts int
			cancel := false
			run := func(data []byte) ([]byte, error) {
				prompts++
				if cancel {
					return nil, ErrElevationCancelled
				}
				helper := New(h, h)
				helper.save = func(c *change) error { backups = append(backups, c); return nil }
				return helper.HandleElevated(data), nil
			}
			s := NewWithElevation(ordinary{h}, ordinary{h}, run)
			if err := h.change(s, tc.to); err != nil {
				t.Fatal(err)
			}
			id := undoID(t, s)
			if prompts != 1 || len(backups) != 1 || backups[0].ID != id || !reflect.DeepEqual(h.currentState(), tc.to) {
				t.Fatalf("first change: %d prompts, %d backups, %v", prompts, len(backups), h.currentState())
			}
			snap, err := s.Snapshot()
			if err != nil || snap.Elevated || snap.Undo.ID != id {
				t.Fatal("host lost undo or gained privileges")
			}
			requireStatus(t, s.Undo(UndoRequest{"other"}), 409)
			cancel = true
			if err := s.Undo(UndoRequest{id}); !errors.Is(err, ErrElevationCancelled) ||
				prompts != 2 || len(backups) != 1 || undoID(t, s) != id || !reflect.DeepEqual(h.currentState(), tc.to) {
				t.Fatalf("cancelled undo lost the previous change: %v", err)
			}
			cancel = false
			if err := s.Undo(UndoRequest{id}); err != nil {
				t.Fatal(err)
			}
			requireStatus(t, s.Undo(UndoRequest{id}), 409)
			if prompts != 3 || len(backups) != 2 || backups[1].ID == id ||
				s.undo != nil || !reflect.DeepEqual(h.currentState(), tc.from) {
				t.Fatalf("undo: %d prompts, %d backups, %v", prompts, len(backups), h.currentState())
			}
		})
	}
}

func TestNoPromptForReadsAndRejectedChanges(t *testing.T) {
	_, h := historyFixture(state{metric(5), metric(9)}, false)
	s := NewWithElevation(ordinary{h}, ordinary{h}, func([]byte) ([]byte, error) {
		t.Fatal("unexpected elevation")
		return nil, nil
	})
	if _, err := s.Snapshot(); err != nil {
		t.Fatal(err)
	}
	id := routeID(h.key)
	if _, err := s.Retention(id); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, s.Create(CreateRequest{}), 400)
	requireStatus(t, s.Create(CreateRequest{h.key.Destination, h.key.NextHop, 6, metric(4), false}), 409)
	requireStatus(t, s.Delete(ChangeRequest{id, metric(99), nil}), 409)
	requireStatus(t, s.Update(ChangeRequest{id, metric(5), metric(65536)}), 400)
	if err := s.Update(ChangeRequest{id, metric(5), metric(5)}); err != nil {
		t.Fatal(err)
	}
	h.routes[0].Origin = 2
	requireStatus(t, s.Delete(ChangeRequest{id, metric(5), nil}), 403)
}

func TestHelperRechecksStateAfterConsent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*historySystem)
	}{
		{"active metric", func(h *historySystem) { h.routes[0].Metric++ }},
		{"persistent metric", func(h *historySystem) { h.durable = metric(10) }},
		{"OS-managed", func(h *historySystem) { h.routes[0].Origin = 2 }},
		{"reused index", func(h *historySystem) { h.adapters[0].LUID++ }},
		{"disconnected", func(h *historySystem) { h.adapters[0].Up = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			helper, h := historyFixture(state{metric(5), metric(9)}, false)
			helper.save = func(*change) error { t.Fatal("stale change saved"); return nil }
			s := NewWithElevation(ordinary{h}, ordinary{h}, func(data []byte) ([]byte, error) {
				tc.mutate(h)
				return helper.HandleElevated(data), nil
			})
			requireStatus(t, s.Update(ChangeRequest{routeID(h.key), metric(5), metric(7)}), 409)
			if h.writes+h.policyWrites != 0 || s.undo != nil {
				t.Fatal("stale change committed")
			}
		})
	}
}

func TestHelperRejectsInvalidRequest(t *testing.T) {
	helper, h := historyFixture(state{}, false)
	helper.save = func(*change) error { t.Fatal("invalid request saved"); return nil }
	op := operation{h.key.Destination, h.key.NextHop, h.key.InterfaceIndex, h.key.LUID, &state{}, &state{Active: metric(7)}}
	data, _ := json.Marshal(op)
	h.admin = false
	_, err := helper.executeOperation(data)
	requireStatus(t, err, 403)
	h.admin = true
	for _, body := range []string{
		"null", "{}", string(data) + " {}", `{"command":"run"}`,
		string(data[:len(data)-1]) + `,"path":"ignored"}`,
		strings.Replace(string(data), `"activeMetric":null,`, "", 1),
		strings.Replace(string(data), `"activeMetric":7`, `"activeMetric":6,"activeMetric":7`, 1),
	} {
		_, err := helper.executeOperation([]byte(body))
		requireStatus(t, err, 400)
	}
	for _, mutate := range []func(*operation){
		func(o *operation) { o.NextHop = "invalid" },
		func(o *operation) { o.NextHop = "" },
		func(o *operation) { o.LUID = 0 },
		func(o *operation) { o.After = &state{Persistent: metric(1)} },
		func(o *operation) { o.After = &state{metric(1), metric(65536)} },
		func(o *operation) { o.Before = &state{metric(2), metric(2)} },
		func(o *operation) { o.Before = o.After },
	} {
		bad := op
		mutate(&bad)
		body, _ := json.Marshal(bad)
		_, err := helper.executeOperation(body)
		requireStatus(t, err, 400)
	}
	h.adapters[0].LUID++
	_, err = helper.executeOperation(data)
	requireStatus(t, err, 409)
}

func TestUncertainResultDoesNotRetryOrOfferOldUndo(t *testing.T) {
	helper, h := historyFixture(state{}, false)
	helper.save = func(*change) error { return nil }
	prompts := 0
	s := NewWithElevation(ordinary{h}, ordinary{h}, func(request []byte) ([]byte, error) {
		prompts++
		reply := helper.HandleElevated(request)
		if prompts == 2 {
			return []byte("{}"), nil
		}
		return reply, nil
	})
	if err := h.change(s, state{Active: metric(1)}); err != nil {
		t.Fatal(err)
	}
	if err := h.change(s, state{Active: metric(2)}); !errors.Is(err, ErrResultUnknown) ||
		prompts != 2 || h.writes != 2 || s.undo != nil {
		t.Fatalf("uncertain write: prompts=%d writes=%d undo=%v err=%v", prompts, h.writes, s.undo, err)
	}
}

func TestHelperFailurePreservesUndoOnlyWhenSafe(t *testing.T) {
	helper, h := historyFixture(state{}, false)
	helper.save = func(*change) error { return nil }
	s := NewWithElevation(ordinary{h}, ordinary{h}, func(request []byte) ([]byte, error) {
		return helper.HandleElevated(request), nil
	})
	if err := h.change(s, state{metric(1), metric(1)}); err != nil {
		t.Fatal(err)
	}
	id := undoID(t, s)
	helper.save = func(*change) error { return errors.New("administrator profile") }
	next := state{metric(2), metric(2)}
	err := h.change(s, next)
	if err == nil || strings.Contains(err.Error(), "administrator profile") || undoID(t, s) != id {
		t.Fatalf("backup failure leaked details or lost undo: %v", err)
	}
	var backup string
	helper.save = func(c *change) error { backup = c.ID; return nil }
	h.afterPolicyWrite = func() error {
		h.durable = metric(19)
		return failedPolicyWrite{}
	}
	err = h.change(s, next)
	requireStatus(t, err, 502)
	if backup == "" || !strings.Contains(err.Error(), backup) || s.undo != nil || *h.durable != 19 {
		t.Fatalf("expected uncertain result with backup ID, got %v", err)
	}
}
