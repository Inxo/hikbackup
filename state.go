package main

import (
	"encoding/json"
	"os"
	"sync"
	"time"
)

// StateEntry records metadata about a successfully downloaded file.
type StateEntry struct {
	Path         string `json:"path"`
	DownloadedAt string `json:"downloaded_at"`
	SizeBytes    int64  `json:"size_bytes"`
}

// State is an in-memory map of downloaded recordings, persisted as JSON.
type State struct {
	mu      sync.Mutex
	Entries map[string]StateEntry `json:"entries"`
}

// loadState reads the state file from disk. If the file does not exist, an
// empty state is returned without error.
func loadState(path string) (*State, error) {
	s := &State{Entries: make(map[string]StateEntry)}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	return s, json.Unmarshal(data, s)
}

// Has reports whether a recording identified by key has already been downloaded.
func (s *State) Has(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.Entries[key]
	return ok
}

// Add records a successfully downloaded file in memory.
func (s *State) Add(key, path string, size int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Entries[key] = StateEntry{
		Path:         path,
		DownloadedAt: time.Now().UTC().Format(time.RFC3339),
		SizeBytes:    size,
	}
}

// Save atomically writes the state to disk by writing a temp file and renaming.
func (s *State) Save(path string) error {
	s.mu.Lock()
	data, err := json.MarshalIndent(s, "", "  ")
	s.mu.Unlock()
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
