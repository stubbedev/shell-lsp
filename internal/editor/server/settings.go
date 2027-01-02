package server

import (
	"maps"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/document/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/config"
	"github.com/stubbedev/shell-lsp/internal/project/workspace"
)

type settingsStore struct {
	mu         sync.Mutex
	global     config.Settings
	folders    map[string]config.Settings
	generation uint64
}

func (s *settingsStore) current() (config.Settings, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.global, s.generation
}

func (s *settingsStore) at(at docstore.Location) (config.Settings, uint64) {
	if !at.Local {
		return s.current()
	}
	return s.under(at.Path)
}

func (s *settingsStore) under(path string) (config.Settings, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if root, ok := workspace.InnermostRoot(path, maps.Keys(s.folders)); ok {
		return s.folders[root], s.generation
	}
	return s.global, s.generation
}

func (s *settingsStore) any(holds func(config.Settings) bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, folder := range s.folders {
		if holds(folder) {
			return true
		}
	}
	return holds(s.global)
}

func (s *settingsStore) start(settings config.Settings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.global = settings
}

func (s *settingsStore) setGlobal(settings config.Settings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.global = settings
	s.generation++
}

func (s *settingsStore) setAll(global *config.Settings, folders map[string]config.Settings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if global != nil {
		s.global = *global
	}
	s.folders = folders
	s.generation++
}

func (s *settingsStore) outdate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.generation++
}
