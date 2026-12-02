package exporter

import (
	"sort"

	"github.com/prometheus/client_golang/prometheus"
)

type Collector struct {
	store               *Store
	network             *NetworkMonitor
	bytesDesc           *prometheus.Desc
	clientBytesDesc     *prometheus.Desc
	requestsDesc        *prometheus.Desc
	linesDesc           *prometheus.Desc
	readerSuccess       *prometheus.Desc
	lastSuccessfulAt    *prometheus.Desc
	networkReceive      *prometheus.Desc
	networkTransmit     *prometheus.Desc
	networkReceiveRate  *prometheus.Desc
	networkTransmitRate *prometheus.Desc
	networkSuccess      *prometheus.Desc
	networkLastRead     *prometheus.Desc
}

func NewCollector(store *Store, network *NetworkMonitor) *Collector {
	return &Collector{
		store:   store,
		network: network,
		bytesDesc: prometheus.NewDesc(
			"lancache_bytes_total",
			"Bytes served by LanCache, split by cache and cache result.",
			[]string{"cache", "result"}, nil,
		),
		clientBytesDesc: prometheus.NewDesc(
			"lancache_client_bytes_total",
			"Bytes served to a client, split into cache hits and misses. The other label value combines untracked or invalid client IPs.",
			[]string{"client_ip", "result"}, nil,
		),
		requestsDesc: prometheus.NewDesc(
			"lancache_requests_total",
			"Access-log entries served by LanCache, split by cache and cache result.",
			[]string{"cache", "result"}, nil,
		),
		linesDesc: prometheus.NewDesc(
			"lancache_log_lines_total",
			"Access-log lines classified by processing outcome.",
			[]string{"outcome"}, nil,
		),
		readerSuccess: prometheus.NewDesc(
			"lancache_log_reader_success",
			"Whether the exporter successfully read and checkpointed the access log on its last poll.",
			nil, nil,
		),
		lastSuccessfulAt: prometheus.NewDesc(
			"lancache_log_reader_last_success_timestamp_seconds",
			"Unix timestamp of the last successful access-log poll.",
			nil, nil,
		),
		networkReceive: prometheus.NewDesc(
			"lancache_network_receive_bytes_total",
			"Bytes received by each network interface in the current network namespace.",
			[]string{"interface"}, nil,
		),
		networkTransmit: prometheus.NewDesc(
			"lancache_network_transmit_bytes_total",
			"Bytes transmitted by each network interface in the current network namespace.",
			[]string{"interface"}, nil,
		),
		networkReceiveRate: prometheus.NewDesc(
			"lancache_network_receive_bytes_per_second",
			"Current receive rate in bytes per second for each network interface.",
			[]string{"interface"}, nil,
		),
		networkTransmitRate: prometheus.NewDesc(
			"lancache_network_transmit_bytes_per_second",
			"Current transmit rate in bytes per second for each network interface.",
			[]string{"interface"}, nil,
		),
		networkSuccess: prometheus.NewDesc(
			"lancache_network_reader_success",
			"Whether network interface counters were read successfully on the last poll.",
			nil, nil,
		),
		networkLastRead: prometheus.NewDesc(
			"lancache_network_reader_last_success_timestamp_seconds",
			"Unix timestamp of the last successful network interface poll.",
			nil, nil,
		),
	}
}

func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.bytesDesc
	ch <- c.clientBytesDesc
	ch <- c.requestsDesc
	ch <- c.linesDesc
	ch <- c.readerSuccess
	ch <- c.lastSuccessfulAt
	ch <- c.networkReceive
	ch <- c.networkTransmit
	ch <- c.networkReceiveRate
	ch <- c.networkTransmitRate
	ch <- c.networkSuccess
	ch <- c.networkLastRead
}

func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	snapshot := c.store.snapshot()
	network := c.network.snapshot()
	for _, cache := range supportedCaches {
		counts := snapshot.Counters[cache]
		ch <- prometheus.MustNewConstMetric(c.bytesDesc, prometheus.CounterValue, float64(counts.HitBytes), cache, "hit")
		ch <- prometheus.MustNewConstMetric(c.bytesDesc, prometheus.CounterValue, float64(counts.MissBytes), cache, "miss")
		ch <- prometheus.MustNewConstMetric(c.requestsDesc, prometheus.CounterValue, float64(counts.HitRequests), cache, "hit")
		ch <- prometheus.MustNewConstMetric(c.requestsDesc, prometheus.CounterValue, float64(counts.MissRequests), cache, "miss")
	}
	clientIPs := make([]string, 0, len(snapshot.ClientCounters))
	for clientIP := range snapshot.ClientCounters {
		clientIPs = append(clientIPs, clientIP)
	}
	sort.Strings(clientIPs)
	for _, clientIP := range clientIPs {
		counts := snapshot.ClientCounters[clientIP]
		ch <- prometheus.MustNewConstMetric(c.clientBytesDesc, prometheus.CounterValue, float64(counts.HitBytes), clientIP, "hit")
		ch <- prometheus.MustNewConstMetric(c.clientBytesDesc, prometheus.CounterValue, float64(counts.MissBytes), clientIP, "miss")
	}
	ch <- prometheus.MustNewConstMetric(c.clientBytesDesc, prometheus.CounterValue, float64(snapshot.ClientOverflow.HitBytes), "other", "hit")
	ch <- prometheus.MustNewConstMetric(c.clientBytesDesc, prometheus.CounterValue, float64(snapshot.ClientOverflow.MissBytes), "other", "miss")
	for _, outcome := range lineOutcomes {
		ch <- prometheus.MustNewConstMetric(c.linesDesc, prometheus.CounterValue, float64(snapshot.Lines[outcome]), outcome)
	}
	success := 0.0
	if snapshot.ReaderSuccess {
		success = 1
	}
	ch <- prometheus.MustNewConstMetric(c.readerSuccess, prometheus.GaugeValue, success)
	ch <- prometheus.MustNewConstMetric(c.lastSuccessfulAt, prometheus.GaugeValue, snapshot.LastSuccessfulReadAt)

	for name, counters := range network.Counters {
		ch <- prometheus.MustNewConstMetric(c.networkReceive, prometheus.CounterValue, float64(counters.ReceivedBytes), name)
		ch <- prometheus.MustNewConstMetric(c.networkTransmit, prometheus.CounterValue, float64(counters.TransmittedBytes), name)
	}
	for name, rates := range network.Rates {
		ch <- prometheus.MustNewConstMetric(c.networkReceiveRate, prometheus.GaugeValue, rates.ReceivedBytesPerSecond, name)
		ch <- prometheus.MustNewConstMetric(c.networkTransmitRate, prometheus.GaugeValue, rates.TransmittedBytesPerSecond, name)
	}
	networkSuccess := 0.0
	if network.ReaderSuccess {
		networkSuccess = 1
	}
	ch <- prometheus.MustNewConstMetric(c.networkSuccess, prometheus.GaugeValue, networkSuccess)
	ch <- prometheus.MustNewConstMetric(c.networkLastRead, prometheus.GaugeValue, network.LastSuccessfulReadAt)
}
