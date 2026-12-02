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

type PollStats struct {
	CompleteLines  int
	ProcessedLines int
	IgnoredLines   int
	ParseErrors    int
	HitBytes       uint64
	MissBytes      uint64
	HitRequests    uint64
	MissRequests   uint64
	LogReset       bool
	Offset         int64
	FileSize       int64
}

func NewReader(logPath string, store *Store) *Reader {
	return &Reader{logPath: logPath, store: store}
}

func (r *Reader) Poll() (stats PollStats, resultErr error) {
	r.store.mu.Lock()
	defer r.store.mu.Unlock()

	file, err := os.Open(r.logPath)
	if err != nil {
		return PollStats{}, fmt.Errorf("open %s: %w", r.logPath, err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close access log %s: %w", r.logPath, err))
		}
	}()

	info, err := file.Stat()
	if err != nil {
		return PollStats{}, fmt.Errorf("stat %s: %w", r.logPath, err)
	}

	stats.FileSize = info.Size()
	next := clonePersistedState(r.store.state)
	reset := next.Offset > info.Size()
	if !reset {
		currentFingerprint, err := fingerprintAt(file, next.Offset)
		if err != nil {
			return stats, fmt.Errorf("check log checkpoint: %w", err)
		}
		reset = currentFingerprint != next.Fingerprint
	}
	if reset {
		stats.LogReset = true
		next.Offset = 0
		next.Fingerprint = fingerprint(nil)
	}
	if _, err := file.Seek(next.Offset, io.SeekStart); err != nil {
		return stats, fmt.Errorf("seek access log: %w", err)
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
			stats.CompleteLines++
			next.Lines[record.outcome]++
			switch record.outcome {
			case "ignored":
				stats.IgnoredLines++
			case "parse_error":
				stats.ParseErrors++
			case "processed":
				stats.ProcessedLines++
				counters := next.Counters[record.cache]
				if record.result == "hit" {
					counters.HitBytes += record.bytes
					counters.HitRequests++
					stats.HitBytes += record.bytes
					stats.HitRequests++
				} else {
					counters.MissBytes += record.bytes
					counters.MissRequests++
					stats.MissBytes += record.bytes
					stats.MissRequests++
				}
				next.Counters[record.cache] = counters

				clientCounters, isTracked := next.ClientCounters[record.clientIP]
				if record.clientIP == "" || (!isTracked && len(next.ClientCounters) >= r.store.maxClientIPs) {
					if record.result == "hit" {
						next.ClientOverflow.HitBytes += record.bytes
					} else {
						next.ClientOverflow.MissBytes += record.bytes
					}
				} else {
					if record.result == "hit" {
						clientCounters.HitBytes += record.bytes
					} else {
						clientCounters.MissBytes += record.bytes
					}
					next.ClientCounters[record.clientIP] = clientCounters
				}
			}
			position += int64(bytesRead)
			changed = true
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				return stats, fmt.Errorf("read access log: %w", readErr)
			}
			break
		}
	}

	if !changed {
		r.store.readerSuccess = true
		r.store.lastSuccessfulReadAt = nowUnix()
		stats.Offset = next.Offset
		return stats, nil
	}
	next.Offset = position
	next.Fingerprint, err = fingerprintAt(file, position)
	if err != nil {
		return stats, fmt.Errorf("fingerprint access log checkpoint: %w", err)
	}
	if err := writeStateAtomically(r.store.path, next); err != nil {
		return stats, fmt.Errorf("persist exporter state: %w", err)
	}
	r.store.state = next
	r.store.readerSuccess = true
	r.store.lastSuccessfulReadAt = nowUnix()
	stats.Offset = position
	return stats, nil
}

func nowUnix() float64 {
	return float64(time.Now().UnixNano()) / 1e9
}
