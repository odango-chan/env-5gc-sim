package testkit

import (
	"fmt"
	"github.com/odango-chan/ca-5gc-sim/internal/scheduler"
	"sort"
	"sync"
)

type scheduled struct {
	at   int
	seq  int
	work scheduler.Work
}
type TestScheduler struct {
	mu        sync.Mutex
	binding   string
	durations map[string]int
	now, seq  int
	queue     []scheduled
}

func NewTestScheduler(binding string, durations map[string]int) *TestScheduler {
	cp := map[string]int{}
	for k, v := range durations {
		cp[k] = v
	}
	return &TestScheduler{binding: binding, durations: cp}
}
func (s *TestScheduler) BindingRef() string            { return s.binding }
func (s *TestScheduler) ValidateBinding(v string) bool { return v == s.binding }
func (s *TestScheduler) Schedule(w scheduler.Work) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.durations[w.DelayToken]
	if !ok {
		return &scheduler.UnsupportedDurationError{Token: w.DelayToken}
	}
	s.seq++
	s.queue = append(s.queue, scheduled{at: s.now + d, seq: s.seq, work: w})
	sort.SliceStable(s.queue, func(i, j int) bool {
		if s.queue[i].at != s.queue[j].at {
			return s.queue[i].at < s.queue[j].at
		}
		return s.queue[i].seq < s.queue[j].seq
	})
	return nil
}
func (s *TestScheduler) Wait(token string, terminal func() bool) (bool, error) {
	s.mu.Lock()
	d, ok := s.durations[token]
	if !ok {
		s.mu.Unlock()
		return false, &scheduler.UnsupportedDurationError{Token: token}
	}
	deadline := s.now + d
	s.mu.Unlock()
	for {
		if terminal() {
			return true, nil
		}
		s.mu.Lock()
		if len(s.queue) == 0 || s.queue[0].at > deadline {
			s.now = deadline
			s.mu.Unlock()
			return terminal(), nil
		}
		item := s.queue[0]
		s.queue = s.queue[1:]
		s.now = item.at
		s.mu.Unlock()
		if item.work.Run == nil {
			return false, fmt.Errorf("scheduled work missing callback")
		}
		item.work.Run()
	}
}
func (s *TestScheduler) RunAll() {
	for {
		s.mu.Lock()
		if len(s.queue) == 0 {
			s.mu.Unlock()
			return
		}
		item := s.queue[0]
		s.queue = s.queue[1:]
		s.now = item.at
		s.mu.Unlock()
		if item.work.Run != nil {
			item.work.Run()
		}
	}
}
func (s *TestScheduler) Pending() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.queue) }
