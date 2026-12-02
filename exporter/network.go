package exporter

import (
	"fmt"
	stdnet "net"
	"strings"
	"sync"

	gopsutilnet "github.com/shirou/gopsutil/v4/net"
)

type NetworkCounters struct {
	ReceivedBytes    uint64
	TransmittedBytes uint64
}

type NetworkRates struct {
	ReceivedBytesPerSecond    float64
	TransmittedBytesPerSecond float64
}

type networkSnapshot struct {
	Counters             map[string]NetworkCounters
	Rates                map[string]NetworkRates
	ReaderSuccess        bool
	LastSuccessfulReadAt float64
}

type NetworkMonitor struct {
	mu                   sync.RWMutex
	counters             map[string]NetworkCounters
	rates                map[string]NetworkRates
	readerSuccess        bool
	lastSuccessfulReadAt float64
}

func NewNetworkMonitor() *NetworkMonitor {
	return &NetworkMonitor{
		counters: make(map[string]NetworkCounters),
		rates:    make(map[string]NetworkRates),
	}
}

func (m *NetworkMonitor) Poll() error {
	interfaces, err := stdnet.Interfaces()
	if err != nil {
		m.SetReaderError()
		return fmt.Errorf("list network interfaces: %w", err)
	}
	ioCounters, err := gopsutilnet.IOCounters(true)
	if err != nil {
		m.SetReaderError()
		return fmt.Errorf("read network interface counters: %w", err)
	}

	current := make(map[string]NetworkCounters)
	for _, stats := range ioCounters {
		if isMonitorableInterface(stats.Name, interfaces) {
			current[stats.Name] = NetworkCounters{
				ReceivedBytes:    stats.BytesRecv,
				TransmittedBytes: stats.BytesSent,
			}
		}
	}

	m.setCounters(current, nowUnix())
	return nil
}

func (m *NetworkMonitor) setCounters(current map[string]NetworkCounters, timestamp float64) {
	m.mu.Lock()
	defer m.mu.Unlock()

	rates := make(map[string]NetworkRates, len(current))
	elapsed := timestamp - m.lastSuccessfulReadAt
	if elapsed > 0 {
		for name, counters := range current {
			previous, ok := m.counters[name]
			if !ok || counters.ReceivedBytes < previous.ReceivedBytes || counters.TransmittedBytes < previous.TransmittedBytes {
				continue
			}
			rates[name] = NetworkRates{
				ReceivedBytesPerSecond:    float64(counters.ReceivedBytes-previous.ReceivedBytes) / elapsed,
				TransmittedBytesPerSecond: float64(counters.TransmittedBytes-previous.TransmittedBytes) / elapsed,
			}
		}
	}
	m.counters = current
	m.rates = rates
	m.readerSuccess = true
	m.lastSuccessfulReadAt = timestamp
}

func (m *NetworkMonitor) SetReaderError() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.readerSuccess = false
}

func (m *NetworkMonitor) snapshot() networkSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	counters := make(map[string]NetworkCounters, len(m.counters))
	for name, value := range m.counters {
		counters[name] = value
	}
	rates := make(map[string]NetworkRates, len(m.rates))
	for name, value := range m.rates {
		rates[name] = value
	}
	return networkSnapshot{
		Counters:             counters,
		Rates:                rates,
		ReaderSuccess:        m.readerSuccess,
		LastSuccessfulReadAt: m.lastSuccessfulReadAt,
	}
}

func isMonitorableInterface(name string, interfaces []stdnet.Interface) bool {
	if strings.HasPrefix(strings.ToLower(name), "veth") {
		return false
	}
	for _, iface := range interfaces {
		if iface.Name == name {
			return iface.Flags&stdnet.FlagUp != 0 && iface.Flags&stdnet.FlagLoopback == 0
		}
	}
	return false
}
