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
	if err := reader.Poll(); err != nil {
		t.Fatal(err)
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
	if err := reader.Poll(); err != nil {
		t.Fatal(err)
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
	if err := reader.Poll(); err != nil {
		t.Fatal(err)
	}
	if got := store.snapshot().Counters["steam"]; got.HitBytes != 100 || got.MissBytes != 50 {
		t.Fatalf("restart replayed lines: %#v", got)
	}

	if err := os.WriteFile(logPath, []byte(sampleLine("epicgames", "HIT", "25")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := reader.Poll(); err != nil {
		t.Fatal(err)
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
	if err := NewReader(logPath, store).Poll(); err != nil {
		t.Fatal(err)
	}
	snapshot := store.snapshot()
	if snapshot.Counters["steam"].HitBytes != 5 ||
		snapshot.Lines["processed"] != 1 ||
		snapshot.Lines["ignored"] != 1 ||
		snapshot.Lines["parse_error"] != 1 {
		t.Fatalf("unexpected reader snapshot: %#v", snapshot)
	}
}
