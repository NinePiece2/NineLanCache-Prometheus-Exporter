package exporter

import (
	"net"
	"path/filepath"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func TestMetricsExposeOnlyBoundedLabels(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	network := NewNetworkMonitor()
	network.counters["eth0"] = NetworkCounters{ReceivedBytes: 123, TransmittedBytes: 456}
	network.rates["eth0"] = NetworkRates{ReceivedBytesPerSecond: 12.5, TransmittedBytesPerSecond: 45.6}
	registry := prometheus.NewRegistry()
	registry.MustRegister(NewCollector(store, network))

	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	if len(families) != 12 {
		t.Fatalf("got %d metric families; want 12", len(families))
	}

	rateValues := map[string]float64{}
	for _, family := range families {
		if family.GetName() == "lancache_network_receive_bytes_per_second" ||
			family.GetName() == "lancache_network_transmit_bytes_per_second" {
			for _, metric := range family.GetMetric() {
				rateValues[family.GetName()] = metric.GetGauge().GetValue()
			}
		}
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
				case "interface":
					if label.GetValue() == "" {
						t.Error("interface label cannot be empty")
					}
				case "client_ip":
					if label.GetValue() != "other" && net.ParseIP(label.GetValue()) == nil {
						t.Errorf("invalid client_ip label %q", label.GetValue())
					}
				default:
					t.Errorf("unexpected label %q", label.GetName())
				}
			}
		}
	}
	if got := rateValues["lancache_network_receive_bytes_per_second"]; got != 12.5 {
		t.Errorf("receive rate = %v; want 12.5 bytes/second", got)
	}
	if got := rateValues["lancache_network_transmit_bytes_per_second"]; got != 45.6 {
		t.Errorf("transmit rate = %v; want 45.6 bytes/second", got)
	}
}
