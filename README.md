# NineLanCache Prometheus Exporter

A small Go exporter that reads LanCache `access.log` and exposes bounded-cardinality metrics for Prometheus. It is designed to complement the [NineLanCacheUI](https://github.com/NinePiece2/NineLanCacheUI), not to recreate its web UI.

## Metrics

| Metric | Type | Labels | Meaning |
| --- | --- | --- | --- |
| `lancache_bytes_total` | Counter | `cache`, `result` | Bytes served, split into cache hits and misses |
| `lancache_requests_total` | Counter | `cache`, `result` | Access-log entries, split into cache hits and misses |
| `lancache_log_lines_total` | Counter | `outcome` | Processed, ignored, or malformed log lines |
| `lancache_log_reader_success` | Gauge | none | Whether the last log poll and checkpoint succeeded |
| `lancache_log_reader_last_success_timestamp_seconds` | Gauge | none | Time of the last successful poll |

`cache` is limited to `steam`, `epicgames`, `blizzard`, `riot`, `xboxlive`, `wsus`, and `other`. Client IPs, URLs, download IDs, game IDs, and hostnames are deliberately not labels, preventing sensitive or unbounded dimensions. All non-`HIT` upstream cache statuses are counted as misses, consistent with the UI backend.

The exporter checkpoints its byte offset and cumulative counters in a local JSON state file. State replacement is atomic, so a restart resumes from the last committed complete line. An incomplete final line is held until its newline arrives. If the file is truncated or its contents at the checkpoint change, the reader starts at the beginning of the current file while preserving accumulated counters.

## Run locally

```sh
go run . \
  -log-file /path/to/lancache/logs/access.log \
  -state-file ./data/state.json \
  -listen-address :9469 \
  -poll-interval 2s
```

Metrics are available at `http://localhost:9469/metrics`; `/-/healthy` is a liveness endpoint. A running process remains live if the log is unavailable, but `lancache_log_reader_success` becomes `0` and an error is written to stderr.

## Prometheus

```yaml
scrape_configs:
  - job_name: lancache
    static_configs:
      - targets: ["lancache-exporter:9469"]
```

Example Grafana / PromQL panels:

```promql
# Hit and miss byte rates
sum by (result) (rate(lancache_bytes_total[5m]))

# Bytes by cache over the dashboard-selected time range
sum by (cache) (increase(lancache_bytes_total[$__range]))

# Overall cache hit ratio over the dashboard-selected time range
sum(increase(lancache_requests_total{result="hit"}[$__range]))
/
sum(increase(lancache_requests_total[$__range]))
```

Use node_exporter for network-interface throughput panels rather than adding interface names or network samples to this exporter.

## Docker

Build the image with `docker build -t ninelancache-prometheus-exporter .`. Mount the LanCache log directory read-only and persist `/var/lib/lancache-exporter` across container restarts. Example:

```sh
docker run --rm \
  -p 9469:9469 \
  -v /path/to/lancache/logs:/var/log/lancache:ro \
  -v lancache-exporter-state:/var/lib/lancache-exporter \
  ninelancache-prometheus-exporter
```

## Validation

```sh
go test ./...
go vet ./...
```
