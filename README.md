# NineLanCache Prometheus Exporter

A small Go exporter that reads LanCache `access.log` and exposes bounded-cardinality metrics for Prometheus. It is designed to complement the [NineLanCacheUI](https://github.com/NinePiece2/NineLanCacheUI), not to recreate its web UI.

## Metrics

| Metric | Type | Labels | Meaning |
| --- | --- | --- | --- |
| `lancache_bytes_total` | Counter | `cache`, `result` | Bytes served, split into cache hits and misses |
| `lancache_client_bytes_total` | Counter | `client_ip`, `result` | Bytes served to each tracked client, split into hits and misses |
| `lancache_requests_total` | Counter | `cache`, `result` | Access-log entries, split into cache hits and misses |
| `lancache_log_lines_total` | Counter | `outcome` | Processed, ignored, or malformed log lines |
| `lancache_log_reader_success` | Gauge | none | Whether the last log poll and checkpoint succeeded |
| `lancache_log_reader_last_success_timestamp_seconds` | Gauge | none | Time of the last successful poll |
| `lancache_network_receive_bytes_total` | Counter | `interface` | Bytes received by an active non-loopback interface |
| `lancache_network_transmit_bytes_total` | Counter | `interface` | Bytes transmitted by an active non-loopback interface |
| `lancache_network_receive_bytes_per_second` | Gauge | `interface` | Current receive rate in bytes per second |
| `lancache_network_transmit_bytes_per_second` | Gauge | `interface` | Current transmit rate in bytes per second |
| `lancache_network_reader_success` | Gauge | none | Whether interface counters were read successfully |
| `lancache_network_reader_last_success_timestamp_seconds` | Gauge | none | Time of the last successful interface poll |

`cache` is limited to `steam`, `epicgames`, `blizzard`, `riot`, `xboxlive`, `wsus`, and `other`. URLs, download IDs, game IDs, and hostnames are not labels. Per-client metrics use canonical client IPs, which can reveal private network details; limit who can query `/metrics` accordingly.

Per-client series are capped by `-max-client-ips` (default `256`). The exporter tracks up to that many first-seen valid IPs and groups excess or invalid addresses under `client_ip="other"`. The IP counters and overflow total are persisted atomically with the log checkpoint. Set `-max-client-ips 0` to disable individual IP series and aggregate all client bytes under `other`. Raise the cap before running if you expect more tracked clients; bytes already aggregated into `other` cannot later be attributed to individual IPs.

Network metrics use one `interface` label per active, non-loopback device; down and `veth` interfaces are excluded. This is a bounded set based on the host's network devices. Along with cumulative OS byte counters, the exporter reports receive and transmit byte rates calculated between successful polls. Rates are zero until two polls are available and after a counter reset or new interface is detected.

The exporter checkpoints its byte offset and cumulative counters in a local JSON state file. State replacement is atomic, so a restart resumes from the last committed complete line. An incomplete final line is held until its newline arrives. If the file is truncated or its contents at the checkpoint change, the reader starts at the beginning of the current file while preserving accumulated counters.

## Run locally

```sh
go run . \
  -log-file /path/to/lancache/logs/access.log \
  -state-file ./data/state.json \
  -max-client-ips 256 \
  -listen-address :9469 \
  -poll-interval 2s
```

Metrics are available at `http://localhost:9469/metrics`; `/healthz` is a liveness endpoint. On startup, the exporter reports successful initial network and access-log polls, including the log checkpoint; if there are no new complete lines, it explicitly reports that it is waiting. Later scrape summaries are emitted only when complete lines are read, avoiding idle-poll noise. Logs go to stdout, visible in the terminal or debug output where it is launched. A running process remains live if the log is unavailable, but `lancache_log_reader_success` becomes `0`.

## Prometheus

```yaml
scrape_configs:
  - job_name: lancache
    static_configs:
      - targets: ["lancache-exporter:9469"]
```

Use a target address reachable from the Prometheus process. The service name works when both containers share a Docker network; with host networking, use the host address reachable by Prometheus.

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

# Hit/miss bytes by tracked client over the dashboard-selected time range
sum by (client_ip, result) (increase(lancache_client_bytes_total[$__range]))

# Grafana dashboard variable query for an interface dropdown
label_values(lancache_network_receive_bytes_total, interface)

# Current receive and transmit bytes per second for the selected interface
lancache_network_receive_bytes_per_second{interface="$interface"}
lancache_network_transmit_bytes_per_second{interface="$interface"}
```

For Docker deployments on Linux, use host networking if you want to monitor the host's physical interfaces. With bridge networking, the exporter sees the interfaces in its container network namespace instead.

## Docker

Build the image with `docker build -t ninelancache-prometheus-exporter .`. Mount the LanCache log directory read-only and persist `/var/lib/lancache-exporter` across container restarts. Example:

```sh
docker run --rm \
  --network host \
  -v /path/to/lancache/logs:/var/log/lancache:ro \
  -v lancache-exporter-state:/var/lib/lancache-exporter \
  ninelancache-prometheus-exporter
```

The container runs as UID/GID `65532`. Docker-managed volumes are initialized with the correct ownership. The Compose example instead bind-mounts `/mnt/NvmeSSD/LanCache-Exporter/data` from the host, which hides the image directory and its ownership. Make the host directory and any existing state file accessible to UID/GID `65532`; for the example path:

```sh
sudo chown -R 65532:65532 /mnt/NvmeSSD/LanCache-Exporter/data
```

## Validation

```sh
go test ./...
go vet ./...
```
