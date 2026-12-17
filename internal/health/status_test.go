package health

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestAliveBeforeHeartbeat(t *testing.T) {
	s := NewStatus(time.Minute, time.Minute)
	assert.False(t, s.Alive())
}

func TestAliveAfterHeartbeat(t *testing.T) {
	s := NewStatus(time.Minute, time.Minute)
	s.Heartbeat()
	assert.True(t, s.Alive())
}

func TestAliveStale(t *testing.T) {
	s := NewStatus(time.Millisecond, time.Minute)
	s.Heartbeat()
	time.Sleep(5 * time.Millisecond)
	assert.False(t, s.Alive())
}

func TestReadyRequiresSuccess(t *testing.T) {
	s := NewStatus(time.Minute, time.Minute)
	assert.False(t, s.Ready())

	s.RecordResult(false)
	assert.False(t, s.Ready())

	s.RecordResult(true)
	assert.True(t, s.Ready())
}

func TestReadyGoesFalseAfterFailureEvenIfPastSuccessExists(t *testing.T) {
	s := NewStatus(time.Minute, time.Minute)
	s.RecordResult(true)
	assert.True(t, s.Ready())

	s.RecordResult(false)
	assert.False(t, s.Ready())
}

func TestHealthzHandler(t *testing.T) {
	s := NewStatus(time.Minute, time.Minute)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)

	s.HealthzHandler()(rec, req)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)

	s.Heartbeat()
	rec = httptest.NewRecorder()
	s.HealthzHandler()(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestReadyzHandler(t *testing.T) {
	s := NewStatus(time.Minute, time.Minute)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)

	s.ReadyzHandler()(rec, req)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)

	s.RecordResult(true)
	rec = httptest.NewRecorder()
	s.ReadyzHandler()(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
}
