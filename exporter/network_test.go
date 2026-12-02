package exporter

import (
	"net"
	"testing"
)

func TestIsMonitorableInterface(t *testing.T) {
	tests := []struct {
		name       string
		iface      net.Interface
		wantResult bool
	}{
		{
			name:       "up ethernet",
			iface:      net.Interface{Name: "enp3s0", Flags: net.FlagUp | net.FlagBroadcast},
			wantResult: true,
		},
		{
			name:       "loopback",
			iface:      net.Interface{Name: "lo", Flags: net.FlagUp | net.FlagLoopback},
			wantResult: false,
		},
		{
			name:       "down interface",
			iface:      net.Interface{Name: "enp3s0", Flags: net.FlagBroadcast},
			wantResult: false,
		},
		{
			name:       "veth interface",
			iface:      net.Interface{Name: "veth1234", Flags: net.FlagUp},
			wantResult: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isMonitorableInterface(tt.iface.Name, []net.Interface{tt.iface})
			if got != tt.wantResult {
				t.Fatalf("isMonitorableInterface() = %t; want %t", got, tt.wantResult)
			}
		})
	}
}

func TestNetworkRatesUseCounterDeltas(t *testing.T) {
	monitor := NewNetworkMonitor()
	monitor.setCounters(map[string]NetworkCounters{
		"eth0": {ReceivedBytes: 100, TransmittedBytes: 200},
	}, 10)
	monitor.setCounters(map[string]NetworkCounters{
		"eth0": {ReceivedBytes: 500, TransmittedBytes: 800},
	}, 12)

	rates := monitor.snapshot().Rates["eth0"]
	if rates.ReceivedBytesPerSecond != 200 {
		t.Errorf("receive rate = %v; want 200 bytes/second", rates.ReceivedBytesPerSecond)
	}
	if rates.TransmittedBytesPerSecond != 300 {
		t.Errorf("transmit rate = %v; want 300 bytes/second", rates.TransmittedBytesPerSecond)
	}
}

func TestNetworkRatesResetForNewInterfacesAndCounterResets(t *testing.T) {
	monitor := NewNetworkMonitor()
	monitor.setCounters(map[string]NetworkCounters{
		"eth0": {ReceivedBytes: 100, TransmittedBytes: 200},
	}, 10)
	monitor.setCounters(map[string]NetworkCounters{
		"eth0": {ReceivedBytes: 50, TransmittedBytes: 300},
		"eth1": {ReceivedBytes: 100, TransmittedBytes: 200},
	}, 12)

	rates := monitor.snapshot().Rates
	if rates["eth0"] != (NetworkRates{}) {
		t.Errorf("rate after counter reset = %+v; want zero rates", rates["eth0"])
	}
	if rates["eth1"] != (NetworkRates{}) {
		t.Errorf("rate for new interface = %+v; want zero rates", rates["eth1"])
	}
}
