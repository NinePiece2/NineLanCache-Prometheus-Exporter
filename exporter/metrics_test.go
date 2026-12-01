package exporter

import (
	"path/filepath"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func TestMetricsExposeOnlyBoundedLabels(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	registry := prometheus.NewRegistry()
	registry.MustRegister(NewCollector(store))

	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	if len(families) != 5 {
		t.Fatalf("got %d metric families; want 5", len(families))
	}

	for _, family := range families {
		for _, metric := range family.GetMetric() {
			for _, label := range metric.GetLabel() {
				switch label.GetName() {
				case "cache":
					if !isSupportedCache(label.GetValue()) {
						t.Errorf("unbounded cache label value %q", label.GetValue())
					}
				case "result":
					if label.GetValue() != "hit" && label.GetValue() != "miss" {
						t.Errorf("unexpected result label value %q", label.GetValue())
					}
				case "outcome":
					if !isLineOutcome(label.GetValue()) {
						t.Errorf("unexpected outcome label value %q", label.GetValue())
					}
				default:
					t.Errorf("unexpected label %q", label.GetName())
				}
			}
		}
	}
}
