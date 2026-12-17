package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadConfigRequiresEnv(t *testing.T) {
	t.Setenv("QUAY_API_URL", "")
	t.Setenv("QUAY_API_TOKEN", "")
	t.Setenv("AZURE_APP_ROLE_ID", "")
	t.Setenv("AZURE_SERVICE_PRINCIPALS", "")

	_, err := loadConfig()
	require.Error(t, err)
}

func TestLoadConfigValid(t *testing.T) {
	t.Setenv("QUAY_API_URL", "https://quay.example.com/api/v1")
	t.Setenv("QUAY_API_TOKEN", "token")
	t.Setenv("AZURE_APP_ROLE_ID", "11111111-1111-1111-1111-111111111111")
	t.Setenv("AZURE_SERVICE_PRINCIPALS", " sp-1 , sp-2 ")
	t.Setenv("QUAY_POLL_INTERVAL", "5m")

	cfg, err := loadConfig()
	require.NoError(t, err)
	assert.Equal(t, "https://quay.example.com/api/v1", cfg.quayAPIURL)
	assert.Equal(t, []string{"sp-1", "sp-2"}, cfg.servicePrincipals)
	assert.Equal(t, 5*time.Minute, cfg.pollInterval)
}

func TestLoadConfigDefaultPollInterval(t *testing.T) {
	t.Setenv("QUAY_API_URL", "https://quay.example.com/api/v1")
	t.Setenv("QUAY_API_TOKEN", "token")
	t.Setenv("AZURE_APP_ROLE_ID", "11111111-1111-1111-1111-111111111111")
	t.Setenv("AZURE_SERVICE_PRINCIPALS", "sp-1")
	t.Setenv("QUAY_POLL_INTERVAL", "")

	cfg, err := loadConfig()
	require.NoError(t, err)
	assert.Equal(t, defaultPollInterval, cfg.pollInterval)
}

func TestLoadConfigInvalidPollInterval(t *testing.T) {
	t.Setenv("QUAY_API_URL", "https://quay.example.com/api/v1")
	t.Setenv("QUAY_API_TOKEN", "token")
	t.Setenv("AZURE_APP_ROLE_ID", "11111111-1111-1111-1111-111111111111")
	t.Setenv("AZURE_SERVICE_PRINCIPALS", "sp-1")
	t.Setenv("QUAY_POLL_INTERVAL", "not-a-duration")

	_, err := loadConfig()
	require.Error(t, err)
}
