package server

import (
	"runtime/debug"
	"runtime/metrics"
	"sync"
	"time"

	"github.com/stubbedev/shell-lsp/internal/project/hostnav"
)

const (
	memoryReleaseQuiet = 2 * time.Second
	memoryReleaseRest  = 30 * time.Second
	memoryReleaseBurst = 64 << 20
)

type memoryRelease struct {
	mu        sync.Mutex
	timer     *time.Timer
	resting   bool
	stopped   bool
	released  uint64
	quiet     time.Duration
	rest      time.Duration
	burst     uint64
	allocated func() uint64
	rested    func()
	free      func()
}

func newMemoryRelease(projects *hostnav.Projects) *memoryRelease {
	return &memoryRelease{quiet: memoryReleaseQuiet, rest: memoryReleaseRest, burst: memoryReleaseBurst, allocated: heapAllocated, rested: projects.ReleaseIdle, free: debug.FreeOSMemory}
}

func heapAllocated() uint64 {
	sample := []metrics.Sample{{Name: "/gc/heap/allocs:bytes"}}
	metrics.Read(sample)
	return sample[0].Value.Uint64()
}

func (m *memoryRelease) schedule() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return
	}
	m.resting = false
	if m.timer != nil {
		m.timer.Reset(m.quiet)
		return
	}
	m.timer = time.AfterFunc(m.quiet, m.fire)
}

func (m *memoryRelease) fire() {
	allocated := m.allocated()
	m.mu.Lock()
	resting := m.resting
	if m.stopped {
		m.mu.Unlock()
		return
	}
	if !resting && allocated-m.released < m.burst {
		m.resting = true
		m.timer.Reset(m.rest)
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	if resting {
		m.rested()
	}
	m.free()
	released := m.allocated()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.released = released
}

func (m *memoryRelease) stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopped = true
	if m.timer != nil {
		m.timer.Stop()
	}
}
