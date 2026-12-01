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
