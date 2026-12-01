package exporter

import (
	"github.com/prometheus/client_golang/prometheus"
)

type Collector struct {
	store            *Store
	bytesDesc        *prometheus.Desc
	requestsDesc     *prometheus.Desc
	linesDesc        *prometheus.Desc
	readerSuccess    *prometheus.Desc
	lastSuccessfulAt *prometheus.Desc
}

func NewCollector(store *Store) *Collector {
	return &Collector{
		store: store,
		bytesDesc: prometheus.NewDesc(
			"lancache_bytes_total",
			"Bytes served by LanCache, split by cache and cache result.",
			[]string{"cache", "result"}, nil,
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
	}
}

func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.bytesDesc
	ch <- c.requestsDesc
	ch <- c.linesDesc
	ch <- c.readerSuccess
	ch <- c.lastSuccessfulAt
}

func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	snapshot := c.store.snapshot()
	for _, cache := range supportedCaches {
		counts := snapshot.Counters[cache]
		ch <- prometheus.MustNewConstMetric(c.bytesDesc, prometheus.CounterValue, float64(counts.HitBytes), cache, "hit")
		ch <- prometheus.MustNewConstMetric(c.bytesDesc, prometheus.CounterValue, float64(counts.MissBytes), cache, "miss")
		ch <- prometheus.MustNewConstMetric(c.requestsDesc, prometheus.CounterValue, float64(counts.HitRequests), cache, "hit")
		ch <- prometheus.MustNewConstMetric(c.requestsDesc, prometheus.CounterValue, float64(counts.MissRequests), cache, "miss")
	}
	for _, outcome := range lineOutcomes {
		ch <- prometheus.MustNewConstMetric(c.linesDesc, prometheus.CounterValue, float64(snapshot.Lines[outcome]), outcome)
	}
	success := 0.0
	if snapshot.ReaderSuccess {
		success = 1
	}
	ch <- prometheus.MustNewConstMetric(c.readerSuccess, prometheus.GaugeValue, success)
	ch <- prometheus.MustNewConstMetric(c.lastSuccessfulAt, prometheus.GaugeValue, snapshot.LastSuccessfulReadAt)
}
