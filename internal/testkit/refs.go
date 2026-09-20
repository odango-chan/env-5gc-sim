package testkit

import (
	"fmt"
	"sync"
)

type RefFactory struct {
	mu       sync.Mutex
	counters map[string]int
}

func NewRefFactory() *RefFactory { return &RefFactory{counters: map[string]int{}} }
func (r *RefFactory) Next(kind string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.counters[kind]++
	return fmt.Sprintf("%s-%03d", kind, r.counters[kind])
}
