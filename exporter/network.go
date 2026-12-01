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

type networkSnapshot struct {
	Counters             map[string]NetworkCounters
	ReaderSuccess        bool
	LastSuccessfulReadAt float64
}

type NetworkMonitor struct {
	mu                   sync.RWMutex
	counters             map[string]NetworkCounters
	readerSuccess        bool
	lastSuccessfulReadAt float64
}

func NewNetworkMonitor() *NetworkMonitor {
	return &NetworkMonitor{counters: make(map[string]NetworkCounters)}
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

	m.mu.Lock()
	m.counters = current
	m.readerSuccess = true
	m.lastSuccessfulReadAt = nowUnix()
	m.mu.Unlock()
	return nil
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
	return networkSnapshot{
		Counters:             counters,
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
