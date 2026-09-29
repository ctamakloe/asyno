package application

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"acyno/internal/filelock"
)

// LastSet records the last key Acyno successfully bound to a device. It is Acyno's own
// record, not device state: another tool or computer may have changed the button since,
// and the 5131:2019 firmware can't be asked.
type LastSet struct {
	Key string    `json:"key"`
	At  time.Time `json:"at"`
}

// Store persists LastSet records by device ID.
type Store interface {
	Get(deviceID string) (*LastSet, error)
	Put(deviceID string, rec LastSet) error
}

// MemoryStore keeps records for the life of the process (tests, or no writable home).
type MemoryStore struct {
	mu   sync.Mutex
	recs map[string]LastSet
}

func (m *MemoryStore) Get(id string) (*LastSet, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.recs[id]; ok {
		return &r, nil
	}
	return nil, nil
}

func (m *MemoryStore) Put(id string, rec LastSet) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.recs == nil {
		m.recs = map[string]LastSet{}
	}
	m.recs[id] = rec
	return nil
}

// FileStore keeps records in a small JSON file shared by the CLI and the workspace.
type FileStore struct {
	Path string
	mu   sync.Mutex
}

// DefaultStorePath is <user config dir>/Acyno/bindings.json:
// ~/Library/Application Support/Acyno/bindings.json on macOS.
func DefaultStorePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Acyno", "bindings.json"), nil
}

type storeFile struct {
	Devices map[string]LastSet `json:"devices"`
}

func (f *FileStore) load() (storeFile, error) {
	sf := storeFile{Devices: map[string]LastSet{}}
	b, err := os.ReadFile(f.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return sf, nil
	}
	if err != nil {
		return sf, err
	}
	if err := json.Unmarshal(b, &sf); err != nil {
		return storeFile{Devices: map[string]LastSet{}}, err
	}
	if sf.Devices == nil {
		sf.Devices = map[string]LastSet{}
	}
	return sf, nil
}

func (f *FileStore) Get(id string) (*LastSet, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sf, err := f.load()
	if err != nil {
		return nil, err
	}
	if r, ok := sf.Devices[id]; ok {
		return &r, nil
	}
	return nil, nil
}

// Put rewrites the file atomically (temp file + rename), so a concurrent reader in the
// other interface never sees a partial file. The read-modify-write runs under a lock
// file shared by all Acyno processes, so concurrent binds keep each other's records.
func (f *FileStore) Put(id string, rec LastSet) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	release, err := filelock.Acquire(f.Path+".lock", 5*time.Second)
	if err != nil {
		return err
	}
	defer release()
	sf, err := f.load()
	if err != nil {
		sf = storeFile{Devices: map[string]LastSet{}} // unreadable: start over
	}
	sf.Devices[id] = rec
	b, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.Path), ".bindings-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), f.Path)
}
