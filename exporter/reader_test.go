package exporter

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReaderPersistsCountersAndHandlesPartialLinesAndReplacement(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "access.log")
	statePath := filepath.Join(dir, "state", "state.json")
	initial := sampleLine("steam", "HIT", "100")
	if err := os.WriteFile(logPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := OpenStore(statePath)
	if err != nil {
		t.Fatal(err)
	}
	reader := NewReader(logPath, store)
	stats, err := reader.Poll()
	if err != nil {
		t.Fatal(err)
	}
	if stats.Offset != 0 || stats.FileSize != int64(len(initial)) {
		t.Fatalf("unexpected initial checkpoint: %#v", stats)
	}
	if got := store.snapshot().Counters["steam"].HitBytes; got != 0 {
		t.Fatalf("partial line counted as %d bytes; want 0", got)
	}

	file, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("\n" + sampleLine("steam", "MISS", "50") + "\n"); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	stats, err = reader.Poll()
	if err != nil {
		t.Fatal(err)
	}
	if stats.CompleteLines != 2 || stats.ProcessedLines != 2 || stats.HitBytes != 100 || stats.MissBytes != 50 {
		t.Fatalf("unexpected poll summary: %#v", stats)
	}
	got := store.snapshot().Counters["steam"]
	if got.HitBytes != 100 || got.MissBytes != 50 || got.HitRequests != 1 || got.MissRequests != 1 {
		t.Fatalf("unexpected counters after complete lines: %#v", got)
	}

	store, err = OpenStore(statePath)
	if err != nil {
		t.Fatal(err)
	}
	reader = NewReader(logPath, store)
	if _, err := reader.Poll(); err != nil {
		t.Fatal(err)
	}
	if got := store.snapshot().Counters["steam"]; got.HitBytes != 100 || got.MissBytes != 50 {
		t.Fatalf("restart replayed lines: %#v", got)
	}

	if err := os.WriteFile(logPath, []byte(sampleLine("epicgames", "HIT", "25")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stats, err = reader.Poll()
	if err != nil {
		t.Fatal(err)
	}
	if !stats.LogReset || stats.CompleteLines != 1 || stats.HitBytes != 25 {
		t.Fatalf("unexpected replacement-log summary: %#v", stats)
	}
	got = store.snapshot().Counters["epicgames"]
	if got.HitBytes != 25 || got.HitRequests != 1 {
		t.Fatalf("replacement log not read from beginning: %#v", got)
	}
}

func TestReaderCountsIgnoredAndInvalidLines(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "access.log")
	statePath := filepath.Join(dir, "state.json")
	content := sampleLine("steam", "HIT", "5") + "\n" +
		sampleLineWithReferer("steam", "HIT", "10", skipReferer) + "\n" +
		"not a log line\n"
	if err := os.WriteFile(logPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(statePath)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := NewReader(logPath, store).Poll()
	if err != nil {
		t.Fatal(err)
	}
	if stats.CompleteLines != 3 || stats.ProcessedLines != 1 || stats.IgnoredLines != 1 || stats.ParseErrors != 1 {
		t.Fatalf("unexpected poll summary: %#v", stats)
	}
	snapshot := store.snapshot()
	if snapshot.Counters["steam"].HitBytes != 5 ||
		snapshot.Lines["processed"] != 1 ||
		snapshot.Lines["ignored"] != 1 ||
		snapshot.Lines["parse_error"] != 1 {
		t.Fatalf("unexpected reader snapshot: %#v", snapshot)
	}
}

func TestReaderBoundsClientSeriesAndPersistsOverflow(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "access.log")
	statePath := filepath.Join(dir, "state.json")
	content := sampleLineForClient("steam", "HIT", "10", "192.168.1.10") + "\n" +
		sampleLineForClient("steam", "MISS", "20", "192.168.1.11") + "\n" +
		sampleLineForClient("steam", "HIT", "30", "192.168.1.12") + "\n" +
		sampleLineForClient("steam", "MISS", "40", "not-an-ip") + "\n"
	if err := os.WriteFile(logPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := OpenStore(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ConfigureMaxClientIPs(2); err != nil {
		t.Fatal(err)
	}
	if _, err := NewReader(logPath, store).Poll(); err != nil {
		t.Fatal(err)
	}

	got := store.snapshot()
	if len(got.ClientCounters) != 2 {
		t.Fatalf("tracked %d clients; want 2", len(got.ClientCounters))
	}
	if got.ClientCounters["192.168.1.10"].HitBytes != 10 ||
		got.ClientCounters["192.168.1.11"].MissBytes != 20 ||
		got.ClientOverflow.HitBytes != 30 ||
		got.ClientOverflow.MissBytes != 40 {
		t.Fatalf("unexpected client byte counters: %#v; overflow: %#v", got.ClientCounters, got.ClientOverflow)
	}

	store, err = OpenStore(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ConfigureMaxClientIPs(1); err != nil {
		t.Fatal(err)
	}
	got = store.snapshot()
	if len(got.ClientCounters) != 1 ||
		got.ClientCounters["192.168.1.11"].MissBytes != 20 ||
		got.ClientOverflow.HitBytes != 40 ||
		got.ClientOverflow.MissBytes != 40 {
		t.Fatalf("unexpected counters after lowering client cap: %#v; overflow: %#v", got.ClientCounters, got.ClientOverflow)
	}
}

func TestOpenStoreAcceptsStateWithoutClientCounters(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state.json")
	legacyState := `{"version":1,"offset":123,"fingerprint":"legacy","counters":{},"lines":{}}`
	if err := os.WriteFile(statePath, []byte(legacyState), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.snapshot().ClientCounters; got == nil {
		t.Fatal("client counter map was not initialized")
	}
}
