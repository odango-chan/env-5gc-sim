package scheduler

import (
	"fmt"
	"sort"
	"sync"
)

type scheduled struct {
	at   int
	seq  uint64
	work Work
}

// Local is the process-owned deterministic logical scheduler. It advances
// only its own integer logical clock and has no external Environment binding.
type Local struct {
	mu        sync.Mutex
	binding   string
	durations map[string]int
	now       int
	seq       uint64
	queue     []scheduled
}

func NewLocal(bindingRef string, durations map[string]int) *Local {
	cp := make(map[string]int, len(durations))
	for token, duration := range durations {
		cp[token] = duration
	}
	return &Local{binding: bindingRef, durations: cp}
}

func (s *Local) BindingRef() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.binding
}

func (s *Local) ValidateBinding(ref string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return ref != "" && ref == s.binding
}

// Rebind is called only by the explicit owner reset path. It invalidates
// queued work from the prior generation and starts a new logical timeline.
func (s *Local) Rebind(bindingRef string) error {
	if bindingRef == "" {
		return fmt.Errorf("scheduler bindingRef required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.binding = bindingRef
	s.now = 0
	s.seq = 0
	s.queue = nil
	return nil
}

func (s *Local) Schedule(w Work) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.durations[w.DelayToken]
	if !ok {
		return &UnsupportedDurationError{Token: w.DelayToken}
	}
	if d < 0 {
		return fmt.Errorf("negative logical duration for token %q", w.DelayToken)
	}
	s.seq++
	s.queue = append(s.queue, scheduled{at: s.now + d, seq: s.seq, work: w})
	sort.Slice(s.queue, func(i, j int) bool {
		if s.queue[i].at != s.queue[j].at {
			return s.queue[i].at < s.queue[j].at
		}
		return s.queue[i].seq < s.queue[j].seq
	})
	return nil
}

func (s *Local) Wait(token string, terminal func() bool) (bool, error) {
	s.mu.Lock()
	d, ok := s.durations[token]
	if !ok {
		s.mu.Unlock()
		return false, &UnsupportedDurationError{Token: token}
	}
	if d < 0 {
		s.mu.Unlock()
		return false, fmt.Errorf("negative logical duration for token %q", token)
	}
	deadline := s.now + d
	s.mu.Unlock()
	for {
		if terminal != nil && terminal() {
			return true, nil
		}
		s.mu.Lock()
		if len(s.queue) == 0 || s.queue[0].at > deadline {
			if s.now < deadline {
				s.now = deadline
			}
			s.mu.Unlock()
			if terminal == nil {
				return false, nil
			}
			return terminal(), nil
		}
		item := s.queue[0]
		s.queue = s.queue[1:]
		if s.now < item.at {
			s.now = item.at
		}
		s.mu.Unlock()
		if item.work.Run == nil {
			return false, fmt.Errorf("scheduled work missing callback")
		}
		item.work.Run()
	}
}

func (s *Local) RunAll() {
	for {
		s.mu.Lock()
		if len(s.queue) == 0 {
			s.mu.Unlock()
			return
		}
		item := s.queue[0]
		s.queue = s.queue[1:]
		if s.now < item.at {
			s.now = item.at
		}
		s.mu.Unlock()
		if item.work.Run != nil {
			item.work.Run()
		}
	}
}

func (s *Local) Pending() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue)
}
