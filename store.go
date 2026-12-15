package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/discom-net-metering-tracker/internal/netmeter"
)

// Store keeps the register in memory and on disk in one plain JSON file.
//
// There is no database and no server beyond the loopback interface. The file
// sits wherever the installer points -data at, so it can live in a folder that
// is already backed up. Writes go to a temporary file in the same directory
// and are renamed over the old one, so a crash or a full disk leaves the
// previous good file intact rather than half of a new one.
//
// The file holds customers' names, service addresses, consumer numbers and
// phone numbers. It is written 0600 — readable by the account that runs the
// tool and by nobody else on the machine — and it is never sent anywhere.
type Store struct {
	mu       sync.RWMutex
	path     string
	register *netmeter.Register
}

// OpenStore loads the data file, or starts an empty register if there is not
// one yet. It does not create the file until something is saved.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, register: netmeter.New()}

	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return s, nil
	}
	loaded := netmeter.New()
	if err := json.Unmarshal(raw, loaded); err != nil {
		// A half-read file must stop the tool, not start it empty: an empty
		// register would look like an installer with no pending connections.
		return nil, fmt.Errorf("the data file %s is not valid JSON, so it has not been loaded: %w", absolute, err)
	}
	loaded.Normalise()
	s.register = loaded
	return s, nil
}

// Path is where the data file lives, printed at startup and shown in the
// interface so the installer always knows which file they are editing.
func (s *Store) Path() string { return s.path }

// Read runs fn against the register under a read lock. fn must not keep the
// pointer or change anything behind it.
func (s *Store) Read(fn func(r *netmeter.Register)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.register)
}

// Write runs fn against the register under a write lock and saves the file if
// fn succeeds. Nothing is saved if fn fails, and the domain validates every
// entry before it touches the history, so a rejected entry leaves memory
// untouched too.
func (s *Store) Write(fn func(r *netmeter.Register) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(s.register); err != nil {
		return err
	}
	return s.save()
}

// save writes the data file atomically: a temporary file in the same
// directory, flushed to disk, then renamed over the target.
func (s *Store) save() error {
	raw, err := json.MarshalIndent(s.register, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the register: %w", err)
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened

	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
