package nixeval

import (
	"cmp"
	"container/heap"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type storedFile struct {
	name     string
	modified time.Time
}

// storedFiles is what the cache directory held when it was listed, and what this
// process wrote since. Other processes write to the directory and mark files as
// used too, so a file is looked at once more before it goes.
type storedFiles struct {
	oldest  oldestFirst
	sizes   map[string]int64
	total   int64
	written int64
}

type oldestFirst []storedFile

func (f oldestFirst) Len() int { return len(f) }

func (f oldestFirst) Less(i, j int) bool {
	return cmp.Or(f[i].modified.Compare(f[j].modified), strings.Compare(f[i].name, f[j].name)) < 0
}

func (f oldestFirst) Swap(i, j int) { f[i], f[j] = f[j], f[i] }

func (f *oldestFirst) Push(file any) {
	stored, ok := file.(storedFile)
	if !ok {
		panic("nixeval: the cache listing was given a foreign value")
	}
	*f = append(*f, stored)
}

func (f *oldestFirst) Pop() any {
	last := len(*f) - 1
	file := (*f)[last]
	*f = (*f)[:last]
	return file
}

func listStored(dir string) (*storedFiles, error) {
	listed, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	s := &storedFiles{sizes: make(map[string]int64, len(listed)), oldest: make(oldestFirst, 0, len(listed))}
	for _, item := range listed {
		info, err := item.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		s.total += info.Size()
		s.sizes[item.Name()] = info.Size()
		s.oldest = append(s.oldest, storedFile{name: item.Name(), modified: info.ModTime()})
	}
	heap.Init(&s.oldest)
	return s, nil
}

func (s *storedFiles) add(file storedFile, size int64) {
	before, held := s.sizes[file.name]
	s.total += size - before
	s.written += size
	s.sizes[file.name] = size
	if !held {
		heap.Push(&s.oldest, file)
	}
}

func (s *storedFiles) forget(name string) {
	s.total -= s.sizes[name]
	delete(s.sizes, name)
}

func (s *storedFiles) shrink(dir string, budget int64, keep string) error {
	var kept []storedFile
	var problems []error
	for s.total > budget && len(s.oldest) > 0 {
		file, _ := heap.Pop(&s.oldest).(storedFile)
		if file.name == keep {
			kept = append(kept, file)
			continue
		}
		path := filepath.Join(dir, file.name)
		info, err := os.Lstat(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			s.forget(file.name)
			continue
		case err == nil && !info.ModTime().Equal(file.modified):
			heap.Push(&s.oldest, storedFile{name: file.name, modified: info.ModTime()})
			continue
		case err == nil:
			err = os.Remove(path)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			problems = append(problems, err)
			kept = append(kept, file)
			continue
		}
		s.forget(file.name)
	}
	for _, file := range kept {
		heap.Push(&s.oldest, file)
	}
	return errors.Join(problems...)
}
