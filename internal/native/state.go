package native

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"project/backend/api/model"
)

var modes = [...]struct{ key, label string }{
	{"standard", "osu!"}, {"taiko", "osu!taiko"}, {"mania", "osu!mania"}, {"catch", "osu!catch"},
}

type API interface {
	GetUser(string, string) (*model.MyUserStruct, error)
	GetStatsUpdates(int, string) ([]*model.UserStats, error)
	CreateNewClient() error
	IsClientValid() bool
	SaveOsuAuthCredentials(string, string) error
}

type Player struct {
	Key, Name string
	Profile   *model.MyUserStruct
	Mode      int
	Loading   bool
	Err       error
	History   []*model.UserStats
	request   uint64
}

type cacheKey struct{ id, mode int }
type cacheEntry struct {
	history []*model.UserStats
	loaded  time.Time
}

type playerResult struct {
	key     string
	request uint64
	profile *model.MyUserStruct
	history []*model.UserStats
	err     error
	fresh   bool
}

// State belongs to the UI thread. Workers return immutable results to that thread.
type State struct {
	Players     []Player
	DefaultMode int
	Revision    uint64
	Notice      string
	Ready       bool
	AuthBusy    bool
	api         API
	cache       map[cacheKey]cacheEntry
	next        uint64
	ctx         context.Context
	cancel      context.CancelFunc
	tasks       chan func()
	results     chan func()
	wake        func()
}

func NewState(api API, wake func()) *State {
	ctx, cancel := context.WithCancel(context.Background())
	s := &State{
		api: api, cache: make(map[cacheKey]cacheEntry), ctx: ctx, cancel: cancel,
		tasks: make(chan func(), 32), results: make(chan func(), 16), wake: wake,
	}
	for range 4 {
		go s.worker()
	}
	return s
}

func (s *State) Close() { s.cancel() }

func (s *State) worker() {
	for {
		select {
		case <-s.ctx.Done():
			return
		case task := <-s.tasks:
			if s.ctx.Err() != nil {
				return
			}
			task()
		}
	}
}

func (s *State) publish(apply func()) {
	if s.ctx.Err() != nil {
		return
	}
	select {
	case <-s.ctx.Done():
	case s.results <- apply:
		if s.wake != nil {
			s.wake()
		}
	}
}

func (s *State) Drain() {
	if s.ctx.Err() != nil {
		return
	}
	for {
		select {
		case apply := <-s.results:
			apply()
		default:
			return
		}
	}
}

func (s *State) enqueue(task func()) bool {
	select {
	case s.tasks <- task:
		return true
	default:
		return false
	}
}

func (s *State) Initialize(read func() (string, string, error), done func(string, string)) {
	s.AuthBusy = true
	s.enqueue(func() {
		id, secret, err := read()
		ready := false
		if err == nil && id != "" && secret != "" {
			if !s.api.IsClientValid() {
				err = s.api.CreateNewClient()
			}
			ready = err == nil && s.api.IsClientValid()
		}
		s.publish(func() {
			s.AuthBusy, s.Ready = false, ready
			s.Notice = message(err)
			done(id, secret)
		})
	})
}

func (s *State) Save(id, secret string, done func()) {
	if s.AuthBusy {
		return
	}
	id, secret = strings.TrimSpace(id), strings.TrimSpace(secret)
	number, err := strconv.Atoi(id)
	if err != nil || number <= 0 || secret == "" {
		s.Notice = "Enter a positive Client ID and a Client Secret."
		return
	}
	s.AuthBusy = true
	if !s.enqueue(func() {
		err := s.api.SaveOsuAuthCredentials(id, secret)
		s.publish(func() {
			s.AuthBusy = false
			s.Notice = message(err)
			if err == nil {
				s.Ready = true
				s.Notice = "Credentials verified and saved."
				done()
			}
		})
	}) {
		s.AuthBusy = false
		s.Notice = "Too many requests. Try again once one finishes."
	}
}

func (s *State) index(key string) int {
	return slices.IndexFunc(s.Players, func(player Player) bool { return player.Key == key })
}

func (s *State) Add(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		s.Notice = "Enter an osu! username first."
		return false
	}
	if !s.Ready || s.AuthBusy {
		s.Notice = "Verify your API credentials in Settings before adding players."
		return false
	}
	key := strings.ToLower(name)
	if slices.ContainsFunc(s.Players, func(p Player) bool {
		return p.Key == key || strings.EqualFold(p.Name, name)
	}) {
		s.Notice = "That player is already in your comparison."
		return false
	}
	s.Players = append(s.Players, Player{Key: key, Name: name, Mode: s.DefaultMode})
	s.Load(key, s.DefaultMode, false)
	return true
}

func (s *State) Load(key string, mode int, force bool) {
	i := s.index(key)
	if i < 0 || mode < 0 || mode >= len(modes) {
		return
	}
	player := &s.Players[i]
	if player.Mode != mode {
		player.History = nil
	}
	s.next++
	player.request, player.Mode, player.Loading, player.Err = s.next, mode, true, nil
	s.Revision++
	result := playerResult{key: key, request: player.request, profile: player.Profile}
	if player.Profile != nil && !force {
		cached, ok := s.cache[cacheKey{player.Profile.ID, mode}]
		if age := time.Since(cached.loaded); ok && age >= 0 && age < 5*time.Minute {
			result.history = cached.history
			s.apply(result)
			return
		}
	}
	name := player.Name
	if !s.enqueue(func() {
		if result.profile == nil {
			result.profile, result.err = s.api.GetUser(name, modes[mode].key)
		}
		if result.err == nil && (result.profile == nil || result.profile.ID <= 0) {
			result.err = fmt.Errorf("osu! returned an incomplete player profile")
		}
		if result.err == nil && s.ctx.Err() == nil {
			result.history, result.err = s.api.GetStatsUpdates(result.profile.ID, modes[mode].key)
			result.fresh = true
		}
		s.publish(func() { s.apply(result) })
	}) {
		result.err = fmt.Errorf("too many requests. Try again once one finishes")
		s.apply(result)
	}
}

func (s *State) apply(result playerResult) {
	i := s.index(result.key)
	if i < 0 || s.Players[i].request != result.request {
		return
	}
	player := &s.Players[i]
	player.Loading, player.Err = false, result.err
	if result.profile != nil && result.profile.ID > 0 {
		if slices.ContainsFunc(s.Players, func(other Player) bool {
			return other.Key != player.Key && other.Profile != nil && other.Profile.ID == result.profile.ID
		}) {
			player.Err = fmt.Errorf("this player is already in your comparison")
		} else {
			player.Profile, player.Name = result.profile, result.profile.Username
		}
	}
	if player.Err == nil {
		player.History = result.history
		if result.fresh {
			s.cache[cacheKey{player.Profile.ID, player.Mode}] = cacheEntry{result.history, time.Now()}
		}
	}
	s.Revision++
}

func (s *State) Remove(key string) {
	i := s.index(key)
	if i < 0 {
		return
	}
	if profile := s.Players[i].Profile; profile != nil {
		maps.DeleteFunc(s.cache, func(key cacheKey, _ cacheEntry) bool { return key.id == profile.ID })
	}
	s.Players = slices.Delete(s.Players, i, i+1)
	s.Revision++
}

func (s *State) Clear() {
	s.Players = nil
	clear(s.cache)
	s.Revision++
}

func message(err error) string {
	if err == nil {
		return ""
	}
	code, text, found := strings.Cut(err.Error(), ": ")
	if found && code == strings.ToUpper(code) {
		return text
	}
	return err.Error()
}
