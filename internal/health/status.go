// Package health implements liveness and readiness state and HTTP handlers
// for the controller. It has no Kubernetes dependency; it's plain net/http.
package health

import (
	"net/http"
	"sync"
	"time"
)

// Status tracks the controller's liveness and readiness state. The
// reconcile loop updates it; HTTP handlers read it.
type Status struct {
	mu                  sync.RWMutex
	lastHeartbeat       time.Time
	lastSuccess         time.Time
	lastPassSucceeded   bool
	heartbeatTimeout    time.Duration
	readinessStaleAfter time.Duration
}

// NewStatus creates a Status. heartbeatTimeout governs /healthz staleness;
// readinessStaleAfter governs /readyz staleness.
func NewStatus(heartbeatTimeout, readinessStaleAfter time.Duration) *Status {
	return &Status{
		heartbeatTimeout:    heartbeatTimeout,
		readinessStaleAfter: readinessStaleAfter,
	}
}

// Heartbeat records that the reconcile loop is still running. Call this at
// the start of every poll iteration, before any potentially slow network
// calls.
func (s *Status) Heartbeat() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastHeartbeat = time.Now()
}

// RecordResult records the outcome of a completed reconcile pass.
func (s *Status) RecordResult(succeeded bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastPassSucceeded = succeeded
	if succeeded {
		s.lastSuccess = time.Now()
	}
}

// Alive reports whether the reconcile loop has heartbeat recently enough.
func (s *Status) Alive() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.lastHeartbeat.IsZero() {
		return false
	}
	return time.Since(s.lastHeartbeat) < s.heartbeatTimeout
}

// Ready reports whether at least one reconcile pass has succeeded recently
// enough.
func (s *Status) Ready() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.lastSuccess.IsZero() {
		return false
	}
	if !s.lastPassSucceeded {
		return false
	}
	return time.Since(s.lastSuccess) < s.readinessStaleAfter
}

// HealthzHandler serves the liveness probe.
func (s *Status) HealthzHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if s.Alive() {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("stale"))
	}
}

// ReadyzHandler serves the readiness probe.
func (s *Status) ReadyzHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if s.Ready() {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("not ready"))
	}
}
