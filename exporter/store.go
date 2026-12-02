package exporter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

const stateVersion = 1

type CacheCounters struct {
	HitBytes     uint64 `json:"hit_bytes"`
	MissBytes    uint64 `json:"miss_bytes"`
	HitRequests  uint64 `json:"hit_requests"`
	MissRequests uint64 `json:"miss_requests"`
}

type ClientByteCounters struct {
	HitBytes  uint64 `json:"hit_bytes"`
	MissBytes uint64 `json:"miss_bytes"`
}

type persistedState struct {
	Version        int                           `json:"version"`
	Offset         int64                         `json:"offset"`
	Fingerprint    string                        `json:"fingerprint"`
	Counters       map[string]CacheCounters      `json:"counters"`
	Lines          map[string]uint64             `json:"lines"`
	ClientCounters map[string]ClientByteCounters `json:"client_counters,omitempty"`
	ClientOverflow ClientByteCounters            `json:"client_overflow,omitempty"`
}

type snapshot struct {
	Counters             map[string]CacheCounters
	Lines                map[string]uint64
	ClientCounters       map[string]ClientByteCounters
	ClientOverflow       ClientByteCounters
	ReaderSuccess        bool
	LastSuccessfulReadAt float64
}

type Store struct {
	mu                   sync.RWMutex
	path                 string
	state                persistedState
	maxClientIPs         int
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
		for clientIP := range state.ClientCounters {
			ip := net.ParseIP(clientIP)
			if ip == nil || ip.String() != clientIP {
				return nil, fmt.Errorf("invalid client IP %q in state", clientIP)
			}
		}
	}
	if state.Counters == nil {
		state.Counters = make(map[string]CacheCounters)
	}
	if state.Lines == nil {
		state.Lines = make(map[string]uint64)
	}
	if state.ClientCounters == nil {
		state.ClientCounters = make(map[string]ClientByteCounters)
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

	return &Store{path: path, state: state, maxClientIPs: 256}, nil
}

func newPersistedState() persistedState {
	return persistedState{
		Version:        stateVersion,
		Fingerprint:    fingerprint([]byte{}),
		Counters:       make(map[string]CacheCounters),
		Lines:          make(map[string]uint64),
		ClientCounters: make(map[string]ClientByteCounters),
	}
}

func (s *Store) ConfigureMaxClientIPs(limit int) error {
	if limit < 0 {
		return errors.New("maximum client IP count cannot be negative")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	next := clonePersistedState(s.state)
	if len(next.ClientCounters) > limit {
		addresses := make([]string, 0, len(next.ClientCounters))
		for address := range next.ClientCounters {
			addresses = append(addresses, address)
		}
		sort.Slice(addresses, func(i, j int) bool {
			left := next.ClientCounters[addresses[i]]
			right := next.ClientCounters[addresses[j]]
			leftTotal := left.HitBytes + left.MissBytes
			rightTotal := right.HitBytes + right.MissBytes
			if leftTotal == rightTotal {
				return addresses[i] < addresses[j]
			}
			return leftTotal > rightTotal
		})
		for _, address := range addresses[limit:] {
			next.ClientOverflow.add(next.ClientCounters[address])
			delete(next.ClientCounters, address)
		}
		if err := writeStateAtomically(s.path, next); err != nil {
			return fmt.Errorf("persist client IP limit: %w", err)
		}
		s.state = next
	}
	s.maxClientIPs = limit
	return nil
}

func (s *Store) snapshot() snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return snapshot{
		Counters:             cloneCounters(s.state.Counters),
		Lines:                cloneLines(s.state.Lines),
		ClientCounters:       cloneClientCounters(s.state.ClientCounters),
		ClientOverflow:       s.state.ClientOverflow,
		ReaderSuccess:        s.readerSuccess,
		LastSuccessfulReadAt: s.lastSuccessfulReadAt,
	}
}

func (c *ClientByteCounters) add(other ClientByteCounters) {
	c.HitBytes += other.HitBytes
	c.MissBytes += other.MissBytes
}

func clonePersistedState(in persistedState) persistedState {
	return persistedState{
		Version:        in.Version,
		Offset:         in.Offset,
		Fingerprint:    in.Fingerprint,
		Counters:       cloneCounters(in.Counters),
		Lines:          cloneLines(in.Lines),
		ClientCounters: cloneClientCounters(in.ClientCounters),
		ClientOverflow: in.ClientOverflow,
	}
}

func (s *Store) SetReaderError() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readerSuccess = false
}

func writeStateAtomically(path string, state persistedState) (resultErr error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	file, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary state file: %w", err)
	}
	tempPath := file.Name()
	fileClosed := false
	defer func() {
		if !fileClosed {
			if err := file.Close(); err != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("close temporary state file %s: %w", tempPath, err))
			}
		}
		if err := os.Remove(tempPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			resultErr = errors.Join(resultErr, fmt.Errorf("remove temporary state file %s: %w", tempPath, err))
		}
	}()

	if err := file.Chmod(0o600); err != nil {
		return fmt.Errorf("set state file permissions: %w", err)
	}
	if err := json.NewEncoder(file).Encode(state); err != nil {
		return fmt.Errorf("encode state file: %w", err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync state file: %w", err)
	}
	closeErr := file.Close()
	fileClosed = true
	if closeErr != nil {
		return fmt.Errorf("close state file: %w", closeErr)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace state file: %w", err)
	}
	dirFile, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open state directory: %w", err)
	}
	defer func() {
		if err := dirFile.Close(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close state directory: %w", err))
		}
	}()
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

func cloneClientCounters(in map[string]ClientByteCounters) map[string]ClientByteCounters {
	out := make(map[string]ClientByteCounters, len(in))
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
