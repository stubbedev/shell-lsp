package makefile

import (
	"sync"
	"sync/atomic"
)

// settledValues keeps what references expand to once the file is parsed: until
// then an assignment still gains readings. A value found by cutting a cycle
// short depends on where the expansion began, so it is never kept.
type settledValues struct {
	cyclesCut atomic.Uint64

	mu   sync.Mutex
	held map[expansion]value
}

func (s *settledValues) settle() { s.held = map[expansion]value{} }

func (s *settledValues) of(e expansion, expand func() value) value {
	s.mu.Lock()
	v, held := s.held[e]
	settled := s.held != nil
	s.mu.Unlock()
	if held {
		return v
	}
	cut := s.cyclesCut.Load()
	v = expand()
	if !settled || s.cyclesCut.Load() != cut {
		return v
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.held[e] = v
	return v
}
