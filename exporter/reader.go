package exporter

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

type Reader struct {
	logPath string
	store   *Store
}

func NewReader(logPath string, store *Store) *Reader {
	return &Reader{logPath: logPath, store: store}
}

func (r *Reader) Poll() error {
	r.store.mu.Lock()
	defer r.store.mu.Unlock()

	file, err := os.Open(r.logPath)
	if err != nil {
		return fmt.Errorf("open %s: %w", r.logPath, err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat %s: %w", r.logPath, err)
	}

	next := persistedState{
		Version:     r.store.state.Version,
		Offset:      r.store.state.Offset,
		Fingerprint: r.store.state.Fingerprint,
		Counters:    cloneCounters(r.store.state.Counters),
		Lines:       cloneLines(r.store.state.Lines),
	}
	reset := next.Offset > info.Size()
	if !reset {
		currentFingerprint, err := fingerprintAt(file, next.Offset)
		if err != nil {
			return fmt.Errorf("check log checkpoint: %w", err)
		}
		reset = currentFingerprint != next.Fingerprint
	}
	if reset {
		next.Offset = 0
		next.Fingerprint = fingerprint(nil)
	}
	if _, err := file.Seek(next.Offset, io.SeekStart); err != nil {
		return fmt.Errorf("seek access log: %w", err)
	}

	reader := bufio.NewReader(file)
	position := next.Offset
	changed := reset
	for {
		line, readErr := reader.ReadString('\n')
		if len(line) > 0 && readErr == nil {
			bytesRead := len(line)
			line = strings.TrimSuffix(line, "\n")
			line = strings.TrimSuffix(line, "\r")
			record := parseLine(line)
			next.Lines[record.outcome]++
			if record.outcome == "processed" {
				counters := next.Counters[record.cache]
				if record.result == "hit" {
					counters.HitBytes += record.bytes
					counters.HitRequests++
				} else {
					counters.MissBytes += record.bytes
					counters.MissRequests++
				}
				next.Counters[record.cache] = counters
			}
			position += int64(bytesRead)
			changed = true
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				return fmt.Errorf("read access log: %w", readErr)
			}
			break
		}
	}

	if !changed {
		r.store.readerSuccess = true
		r.store.lastSuccessfulReadAt = nowUnix()
		return nil
	}
	next.Offset = position
	next.Fingerprint, err = fingerprintAt(file, position)
	if err != nil {
		return fmt.Errorf("fingerprint access log checkpoint: %w", err)
	}
	if err := writeStateAtomically(r.store.path, next); err != nil {
		return fmt.Errorf("persist exporter state: %w", err)
	}
	r.store.state = next
	r.store.readerSuccess = true
	r.store.lastSuccessfulReadAt = nowUnix()
	return nil
}

func nowUnix() float64 {
	return float64(time.Now().UnixNano()) / 1e9
}
