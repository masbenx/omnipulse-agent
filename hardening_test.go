package main

import (
	"bytes"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDockerHTTPClientReusesSingleInstanceAndUnixSocket(t *testing.T) {
	t.Cleanup(closeDockerHTTPClient)

	tmpDir, err := os.MkdirTemp("/tmp", "op-sock-*")
	if err != nil {
		t.Fatalf("mkdir temp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tmpDir) })
	sockPath := filepath.Join(tmpDir, "d.sock")

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Skipf("unix socket listen unavailable in environment: %v", err)
	}
	defer ln.Close()

	var newConns atomic.Int32
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.URL.Path == "/containers/json":
				_, _ = w.Write([]byte(`[{"Id":"1234567890abcdef","Names":["/demo-app"],"Image":"nginx:alpine","State":"exited","Status":"Exited (0)"}]`))
			default:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			}
		}),
		ConnState: func(_ net.Conn, state http.ConnState) {
			if state == http.StateNew {
				newConns.Add(1)
			}
		},
	}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	c1 := getDockerHTTPClient(sockPath)
	c2 := getDockerHTTPClient(sockPath)
	if c1 != c2 {
		t.Fatalf("expected getDockerHTTPClient to reuse shared client for same socket path")
	}

	const cycles = 20
	for i := 0; i < cycles; i++ {
		containers, err := collectDockerContainers(getDockerHTTPClient(sockPath))
		if err != nil {
			t.Fatalf("cycle %d collectDockerContainers failed: %v", i, err)
		}
		if len(containers) != 1 || containers[0].Name != "demo-app" {
			t.Fatalf("unexpected containers on cycle %d: %+v", i, containers)
		}
	}

	if got := newConns.Load(); got > 2 {
		t.Fatalf("expected pooled Unix socket reuse (<=2 new conns across %d cycles), got %d", cycles, got)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestPostNetworkFlowsAccepts202AndBackoffsOn404(t *testing.T) {
	t.Cleanup(func() {
		networkFlowsNowFunc = time.Now
		resetNetworkFlowsBackoff()
	})
	resetNetworkFlowsBackoff()

	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	networkFlowsNowFunc = func() time.Time { return now }

	var statusToReturn atomic.Int32
	var calls atomic.Int32
	statusToReturn.Store(http.StatusNotFound)

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			code := int(statusToReturn.Load())
			return &http.Response{
				StatusCode: code,
				Status:     http.StatusText(code),
				Body:       io.NopCloser(strings.NewReader(`{"error":"Cannot POST /api/ingest/network-flows"}`)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	var logBuf bytes.Buffer
	logger := log.New(&logBuf, "", 0)
	cfg := Config{BaseURL: "https://api.example.test", Token: "tok", Timeout: 5 * time.Second}
	flows := []NetworkFlowMetric{{SourceIP: "10.0.0.1", DestIP: "10.0.0.2", Protocol: "tcp"}}

	// 1st call gets 404 -> enters 1m cooldown
	if err := postNetworkFlows(client, cfg, logger, flows); err == nil {
		t.Fatalf("expected error on 404")
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 HTTP call, got %d", calls.Load())
	}

	// 2nd call 30s later -> skipped due to cooldown
	now = now.Add(30 * time.Second)
	if err := postNetworkFlows(client, cfg, logger, flows); err != nil {
		t.Fatalf("expected nil during cooldown skip, got %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected no HTTP call during cooldown, got %d", calls.Load())
	}

	// 3rd call after 1m cooldown -> hits backend, still 404 -> enters 5m cooldown
	now = now.Add(31 * time.Second)
	if err := postNetworkFlows(client, cfg, logger, flows); err == nil {
		t.Fatalf("expected error on second 404")
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 HTTP calls after 1m cooldown, got %d", calls.Load())
	}

	// 4th call 2m later -> still skipped (5m cooldown)
	now = now.Add(2 * time.Minute)
	_ = postNetworkFlows(client, cfg, logger, flows)
	if calls.Load() != 2 {
		t.Fatalf("expected still 2 HTTP calls during 5m cooldown, got %d", calls.Load())
	}

	// 5th call after 5m cooldown, backend now returns 202 Accepted -> succeeds & resets backoff
	statusToReturn.Store(http.StatusAccepted)
	now = now.Add(3*time.Minute + time.Second)
	if err := postNetworkFlows(client, cfg, logger, flows); err != nil {
		t.Fatalf("expected 202 Accepted to succeed, got %v", err)
	}
	if calls.Load() != 3 {
		t.Fatalf("expected 3 HTTP calls after recovery, got %d", calls.Load())
	}
	if shouldSkipNetworkFlows(now) {
		t.Fatalf("expected backoff to be reset after 202 Accepted")
	}
}
