package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

const (
	minDelayMS   = 50
	maxDelayMS   = 200
	maxBodyBytes = 5 << 20 // 5 MiB
)

func main() {
	defaultPort := os.Getenv("PORT")
	if defaultPort == "" {
		defaultPort = "9000"
	}

	port := flag.String("port", defaultPort, "port to listen on (127.0.0.1)")
	failRate := flag.Float64("fail-rate", 0.25, "probability (0.0-1.0) of returning 500 Internal Server Error")
	flag.Parse()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /hook", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "failed to read body"})
			return
		}

		delay := time.Duration(minDelayMS+rand.IntN(maxDelayMS-minDelayMS+1)) * time.Millisecond
		timer := time.NewTimer(delay)
		select {
		case <-r.Context().Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		if rand.Float64() < *failRate {
			slog.Warn("mock target simulated failure",
				"status", http.StatusInternalServerError,
				"latency_ms", delay.Milliseconds(),
				"bytes", len(body),
			)
			writeJSON(w, http.StatusInternalServerError, map[string]any{
				"error":      "simulated internal server error",
				"latency_ms": delay.Milliseconds(),
			})
			return
		}

		slog.Info("mock target received webhook",
			"status", http.StatusOK,
			"latency_ms", delay.Milliseconds(),
			"bytes", len(body),
		)
		writeJSON(w, http.StatusOK, map[string]any{
			"status":     "ok",
			"latency_ms": delay.Milliseconds(),
		})
	})

	addr := fmt.Sprintf("127.0.0.1:%s", *port)
	srv := &http.Server{
		Addr:         addr,
		Handler:      mux,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		slog.Info("mock target listening", "url", "http://"+addr+"/hook", "fail_rate", *failRate)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("mock target server error", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	slog.Info("mock target stopped")
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
