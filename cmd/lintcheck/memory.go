package main

import (
	"bufio"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	kibibyte = 1 << 10
	mebibyte = 1 << 20
	gibibyte = 1 << 30

	reservedForLintcheck    = 512 * mebibyte
	shellcheckBase          = 64 * mebibyte
	shellcheckPerScriptByte = 10 * kibibyte
	shellcheckCeiling       = 2 * gibibyte
)

// outsizedScripts need more than their length accounts for: ShellCheck 0.12.0
// is killed on each of them with 4 GiB.
var outsizedScripts = map[string]int64{
	"acme.sh/acme.sh": 5 * gibibyte,
	"nvm/nvm.sh":      5 * gibibyte,
}

func shellcheckMemory(u unit) int64 {
	if _, supported := shellcheckShell(u.detection.Dialect); !supported {
		return 0
	}
	if need, ok := outsizedScripts[u.name()]; ok {
		return need
	}
	return min(shellcheckCeiling, shellcheckBase+shellcheckPerScriptByte*int64(len(u.text)))
}

// withinMemory leaves out of a listing what ShellCheck needs more than room
// for, and names it.
func withinMemory(listing unitListing, room int64) (unitListing, []string) {
	var leftOut []string
	fitting := unitListing{skipped: listing.skipped, units: make([]unit, 0, len(listing.units))}
	for _, u := range listing.units {
		if shellcheckMemory(u) > room {
			leftOut = append(leftOut, u.name())
			continue
		}
		fitting.units = append(fitting.units, u)
	}
	return fitting, leftOut
}

func shellcheckRoom() int64 {
	available, known := availableMemory()
	if !known {
		return math.MaxInt64
	}
	return max(0, int64(min(available, math.MaxInt64))-reservedForLintcheck)
}

func availableMemory() (uint64, bool) {
	available, known := memAvailable()
	limit, limited := cgroupRoom()
	switch {
	case known && limited:
		return min(available, limit), true
	case limited:
		return limit, true
	}
	return available, known
}

func memAvailable() (uint64, bool) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	defer func() { _ = f.Close() }()
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) < 2 || fields[0] != "MemAvailable:" {
			continue
		}
		kib, err := strconv.ParseUint(fields[1], 10, 64)
		return kib * kibibyte, err == nil
	}
	return 0, false
}

func cgroupRoom() (uint64, bool) {
	membership, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return 0, false
	}
	_, path, found := strings.Cut(strings.TrimSpace(string(membership)), "::")
	if !found {
		return 0, false
	}
	var room uint64
	limited := false
	for dir := filepath.Join("/sys/fs/cgroup", path); strings.HasPrefix(dir, "/sys/fs/cgroup"); dir = filepath.Dir(dir) {
		raw, err := os.ReadFile(filepath.Join(dir, "memory.max")) //nolint:gosec // a fixed name in cgroup directories of this process
		if err != nil {
			continue
		}
		value, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
		if err != nil {
			continue
		}
		if !limited || value < room {
			room, limited = value, true
		}
	}
	return room, limited
}
