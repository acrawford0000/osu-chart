package native

import (
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"project/backend/api/model"
)

type testAPI struct {
	history func(int, string) ([]*model.UserStats, error)
	save    func(string, string) error
}

func (a testAPI) GetUser(name, mode string) (*model.MyUserStruct, error) {
	return &model.MyUserStruct{ID: 1, Username: name}, nil
}
func (a testAPI) GetStatsUpdates(id int, mode string) ([]*model.UserStats, error) {
	return a.history(id, mode)
}
func (a testAPI) CreateNewClient() error                         { return nil }
func (a testAPI) IsClientValid() bool                            { return true }
func (a testAPI) SaveOsuAuthCredentials(id, secret string) error { return a.save(id, secret) }

func await(t *testing.T, state *State, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !done() && time.Now().Before(deadline) {
		state.Drain()
		time.Sleep(time.Millisecond)
	}
	if !done() {
		t.Fatal("worker result did not reach UI")
	}
}

func TestPlayerModeRaceAndCacheEviction(t *testing.T) {
	pending, started := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	s := NewState(testAPI{history: func(id int, mode string) ([]*model.UserStats, error) {
		calls.Add(1)
		if mode == "mania" {
			close(started)
			<-pending
			return []*model.UserStats{{PPRank: 2}}, nil
		}
		return []*model.UserStats{{PPRank: 1}}, nil
	}}, nil)
	t.Cleanup(s.Close)
	s.Ready = true
	if !s.Add(" demo ") || s.Add("DEMO") {
		t.Fatal("add/duplicate validation failed")
	}
	loaded := func() bool { return !s.Players[0].Loading }
	await(t, s, loaded)
	s.Load("demo", 2, false)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("mode request did not start")
	}
	s.Load("demo", 0, false)
	if !loaded() || s.Players[0].History[0].PPRank != 1 {
		t.Fatal("cached mode did not restore")
	}
	close(pending)
	select {
	case apply := <-s.results:
		apply()
	case <-time.After(time.Second):
		t.Fatal("mode result did not arrive")
	}
	s.Drain()
	if s.Players[0].Mode != 0 || s.Players[0].History[0].PPRank != 1 {
		t.Fatal("stale response won")
	}
	s.Remove("demo")
	if len(s.cache) != 0 {
		t.Fatal("removed player's history retained")
	}
	s.Add("demo")
	await(t, s, loaded)
	if calls.Load() != 3 {
		t.Fatalf("expected a fresh fetch, got %d calls", calls.Load())
	}
	s.Clear()
	if len(s.Players) != 0 || len(s.cache) != 0 {
		t.Fatal("clear left state behind")
	}
}

func TestCredentialFailureKeepsSessionReady(t *testing.T) {
	s := NewState(testAPI{save: func(id, secret string) error {
		if id == "1" {
			return errors.New("AUTH_INVALID: Rejected credentials.")
		}
		if id != "2" || secret != "test-secret" {
			return fmt.Errorf("unexpected credentials")
		}
		return nil
	}}, nil)
	t.Cleanup(s.Close)
	s.Initialize(func() (string, string, error) { return "1", "test-secret", nil }, func(string, string) {})
	await(t, s, func() bool { return !s.AuthBusy })
	if !s.Ready {
		t.Fatal("valid initial credentials were not restored")
	}
	s.Save("1", "test-secret", func() { t.Error("invalid save succeeded") })
	await(t, s, func() bool { return !s.AuthBusy })
	if !s.Ready || s.Notice != "Rejected credentials." {
		t.Fatal("working auth state was lost")
	}
	saved := false
	s.Save("2", " test-secret ", func() { saved = true })
	await(t, s, func() bool { return saved })
}
