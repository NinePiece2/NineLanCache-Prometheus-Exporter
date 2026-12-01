package exporter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

const stateVersion = 1

type CacheCounters struct {
	HitBytes     uint64 `json:"hit_bytes"`
	MissBytes    uint64 `json:"miss_bytes"`
	HitRequests  uint64 `json:"hit_requests"`
	MissRequests uint64 `json:"miss_requests"`
}

type persistedState struct {
	Version     int                      `json:"version"`
	Offset      int64                    `json:"offset"`
	Fingerprint string                   `json:"fingerprint"`
	Counters    map[string]CacheCounters `json:"counters"`
	Lines       map[string]uint64        `json:"lines"`
}

type snapshot struct {
	Counters             map[string]CacheCounters
	Lines                map[string]uint64
	ReaderSuccess        bool
	LastSuccessfulReadAt float64
}

type Store struct {
	mu                   sync.RWMutex
	path                 string
	state                persistedState
	readerSuccess        bool
	lastSuccessfulReadAt float64
}

func OpenStore(path string) (*Store, error) {
	state := newPersistedState()
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read state file: %w", err)
	}
	if err == nil {
		if err := json.Unmarshal(data, &state); err != nil {
			return nil, fmt.Errorf("decode state file: %w", err)
		}
		if state.Version != stateVersion {
			return nil, fmt.Errorf("unsupported state version %d", state.Version)
		}
		if state.Offset < 0 {
			return nil, errors.New("state offset cannot be negative")
		}
		for cache := range state.Counters {
			if !isSupportedCache(cache) {
				return nil, fmt.Errorf("unknown cache label %q in state", cache)
			}
		}
		for outcome := range state.Lines {
			if !isLineOutcome(outcome) {
				return nil, fmt.Errorf("unknown line outcome %q in state", outcome)
			}
		}
	}
	if state.Counters == nil {
		state.Counters = make(map[string]CacheCounters)
	}
	if state.Lines == nil {
		state.Lines = make(map[string]uint64)
	}
	for _, cache := range supportedCaches {
		if _, ok := state.Counters[cache]; !ok {
			state.Counters[cache] = CacheCounters{}
		}
	}
	for _, outcome := range lineOutcomes {
		if _, ok := state.Lines[outcome]; !ok {
			state.Lines[outcome] = 0
		}
	}

	return &Store{path: path, state: state}, nil
}

func newPersistedState() persistedState {
	return persistedState{
		Version:     stateVersion,
		Fingerprint: fingerprint([]byte{}),
		Counters:    make(map[string]CacheCounters),
		Lines:       make(map[string]uint64),
	}
}

func (s *Store) snapshot() snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return snapshot{
		Counters:             cloneCounters(s.state.Counters),
		Lines:                cloneLines(s.state.Lines),
		ReaderSuccess:        s.readerSuccess,
		LastSuccessfulReadAt: s.lastSuccessfulReadAt,
	}
}

func (s *Store) SetReaderError() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readerSuccess = false
}

func writeStateAtomically(path string, state persistedState) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	file, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary state file: %w", err)
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)

	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return fmt.Errorf("set state file permissions: %w", err)
	}
	if err := json.NewEncoder(file).Encode(state); err != nil {
		_ = file.Close()
		return fmt.Errorf("encode state file: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync state file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close state file: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace state file: %w", err)
	}
	dirFile, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open state directory: %w", err)
	}
	defer dirFile.Close()
	if err := dirFile.Sync(); err != nil {
		return fmt.Errorf("sync state directory: %w", err)
	}
	return nil
}

func fingerprintAt(file *os.File, offset int64) (string, error) {
	const window = 256
	if offset <= 0 {
		return fingerprint(nil), nil
	}
	length := int64(window)
	if offset < length {
		length = offset
	}
	buffer := make([]byte, length)
	if _, err := file.ReadAt(buffer, offset-length); err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return fingerprint(buffer), nil
}

func fingerprint(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func cloneCounters(in map[string]CacheCounters) map[string]CacheCounters {
	out := make(map[string]CacheCounters, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func cloneLines(in map[string]uint64) map[string]uint64 {
	out := make(map[string]uint64, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

var lineOutcomes = []string{"processed", "ignored", "parse_error"}

func isLineOutcome(outcome string) bool {
	for _, known := range lineOutcomes {
		if outcome == known {
			return true
		}
	}
	return false
}
