package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/NinePiece2/NineLanCache-Prometheus-Exporter/exporter"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func main() {
	log.SetOutput(os.Stdout)

	logFile := flag.String("log-file", "/var/log/lancache/access.log", "path to the LanCache access.log")
	stateFile := flag.String("state-file", "/var/lib/lancache-exporter/state.json", "path for durable exporter state")
	listenAddress := flag.String("listen-address", ":9469", "HTTP listen address")
	pollInterval := flag.Duration("poll-interval", 2*time.Second, "how often to check the access log")
	maxClientIPs := flag.Int("max-client-ips", 256, "maximum number of client IPs exposed individually; excess clients are grouped as other")
	flag.Parse()

	if *pollInterval <= 0 {
		log.Fatal("poll-interval must be greater than zero")
	}

	store, err := exporter.OpenStore(*stateFile)
	if err != nil {
		log.Fatalf("open exporter state: %v", err)
	}
	if err := store.ConfigureMaxClientIPs(*maxClientIPs); err != nil {
		log.Fatalf("configure client IP limit: %v", err)
	}
	reader := exporter.NewReader(*logFile, store)
	networkMonitor := exporter.NewNetworkMonitor()

	registry := prometheus.NewRegistry()
	registry.MustRegister(exporter.NewCollector(store, networkMonitor))

	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))
	mux.HandleFunc("/-/healthy", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})

	server := &http.Server{
		Addr:              *listenAddress,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		initialNetworkPoll := true
		initialLogPoll := true
		ticker := time.NewTicker(*pollInterval)
		defer ticker.Stop()

		for {
			if err := networkMonitor.Poll(); err != nil {
				log.Printf("read network interface counters: %v", err)
			} else if initialNetworkPoll {
				log.Printf("initial network interface poll succeeded")
				initialNetworkPoll = false
			}

			stats, err := reader.Poll()
			if err != nil {
				store.SetReaderError()
				log.Printf("read access log: %v", err)
			} else {
				if initialLogPoll {
					log.Printf("initial access-log poll succeeded (checkpoint=%d, file_size=%d bytes)", stats.Offset, stats.FileSize)
					if stats.CompleteLines == 0 {
						log.Printf("no new complete access-log lines; waiting for the log to grow")
					}
					initialLogPoll = false
				}
				if stats.LogReset {
					log.Printf("access log changed or was truncated; resuming from the beginning of the current file")
				}
				if stats.CompleteLines > 0 {
					log.Printf(
						"scraped %d access-log lines: processed=%d ignored=%d parse_errors=%d hit_requests=%d hit_bytes=%d miss_requests=%d miss_bytes=%d",
						stats.CompleteLines,
						stats.ProcessedLines,
						stats.IgnoredLines,
						stats.ParseErrors,
						stats.HitRequests,
						stats.HitBytes,
						stats.MissRequests,
						stats.MissBytes,
					)
				}
			}

			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("HTTP server shutdown: %v", err)
		}
	}()

	log.Printf("serving metrics on %s; reading %s", *listenAddress, *logFile)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("HTTP server: %v", err)
	}
}
