package server

import "sync"

type phase uint8

const (
	starting phase = iota
	running
	shutDown
)

type session struct {
	mu     sync.Mutex
	phase  phase
	client ClientCapabilities
}

func (s *session) begin(client ClientCapabilities) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.phase, s.client = running, client
}

func (s *session) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.phase = shutDown
}

func (s *session) isInitialized() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.phase != starting
}

func (s *session) isShutdown() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.phase == shutDown
}

func (s *session) clientCapabilities() ClientCapabilities {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.client
}
