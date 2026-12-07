package gamekit

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
)

// DataDir is SetupMan's own data folder (%APPDATA%\SetupMan, or the test folder's, D-207). main sets it before
// the games start; games keep what they learn there (Memory). "" = nothing is kept between runs.
var DataDir string

// Memory is what a game learned that its files don't say, kept in a small JSON file in DataDir: iRacing's setup
// values from its session text (D-281), which car a RaceRoom or AMS2 setup file is for (D-282, D-283).
type Memory[T any] struct {
	File string // file name in DataDir

	mu     sync.Mutex
	loaded bool
	m      map[string]T
}

func (mem *Memory[T]) load() {
	if mem.loaded {
		return
	}
	mem.loaded, mem.m = true, map[string]T{}
	if DataDir == "" {
		return
	}
	b, err := os.ReadFile(filepath.Join(DataDir, mem.File))
	if err != nil {
		return
	}
	if err := json.Unmarshal(b, &mem.m); err != nil {
		log.Printf("%s can't be read (%v): started anew", mem.File, err)
		mem.m = map[string]T{}
	}
}

// Get returns what is kept for a key.
func (mem *Memory[T]) Get(key string) (T, bool) {
	mem.mu.Lock()
	defer mem.mu.Unlock()
	mem.load()
	v, ok := mem.m[key]
	return v, ok
}

// Set keeps a value and writes the file (only when something changed); it reports whether it changed.
func (mem *Memory[T]) Set(key string, v T) bool {
	mem.mu.Lock()
	defer mem.mu.Unlock()
	mem.load()
	if old, ok := mem.m[key]; ok {
		a, _ := json.Marshal(old)
		b, _ := json.Marshal(v)
		if string(a) == string(b) {
			return false
		}
	}
	mem.m[key] = v
	mem.save()
	return true
}

// Each calls f for every kept value (not in any order); f must not call the Memory.
func (mem *Memory[T]) Each(f func(key string, v T)) {
	mem.mu.Lock()
	defer mem.mu.Unlock()
	mem.load()
	for k, v := range mem.m {
		f(k, v)
	}
}

// save writes the whole file (a new file renamed over the old one, so a crash never leaves half a file).
func (mem *Memory[T]) save() {
	if DataDir == "" {
		return
	}
	b, err := json.Marshal(mem.m)
	if err != nil {
		return
	}
	p := filepath.Join(DataDir, mem.File)
	tmp := p + ".new"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		log.Printf("%s can't be written: %v", mem.File, err)
		return
	}
	if err := os.Rename(tmp, p); err != nil {
		log.Printf("%s can't be written: %v", mem.File, err)
	}
}
