// Command azure-quay-role-assigner polls Quay organizations and teams and
// reconciles Microsoft Entra ID app role assignments so that only
// Quay-relevant groups appear in a user's Entra group claim.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	azureclient "github.com/dronenb/azure-quay-role-assigner/internal/azure"
	"github.com/dronenb/azure-quay-role-assigner/internal/controller"
	"github.com/dronenb/azure-quay-role-assigner/internal/health"
	"github.com/dronenb/azure-quay-role-assigner/internal/quay"
)

const (
	defaultPollInterval = 10 * time.Minute
	defaultMetricsAddr  = ":8080"
	defaultHealthAddr   = ":8081"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	cfg, err := loadConfig()
	if err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var quayClient *quay.Client
	if cfg.quayFederatedResource != "" {
		quayClient = quay.NewFederatedClient(cfg.quayAPIURL, cfg.quayFederatedResource, cfg.quayFederatedTokenFile)
	} else {
		quayClient = quay.NewClient(cfg.quayAPIURL, cfg.quayAPIToken)
	}

	azureClient, err := azureclient.NewClient(ctx, cfg.servicePrincipals, cfg.appRoleID)
	if err != nil {
		logger.Error("failed to create azure client", "error", err)
		os.Exit(1)
	}

	status := health.NewStatus(3*cfg.pollInterval, 3*cfg.pollInterval)
	ctrl := controller.New(quayClient, azureClient, status, logger, cfg.pollInterval)

	go serveMetrics(logger)
	go serveHealth(logger, status)

	ctrl.Run(ctx)
}

type config struct {
	quayAPIURL             string
	quayAPIToken           string
	quayFederatedResource  string
	quayFederatedTokenFile string
	servicePrincipals      []string
	appRoleID              string
	pollInterval           time.Duration
}

func loadConfig() (config, error) {
	cfg := config{
		quayAPIURL:             os.Getenv("QUAY_API_URL"),
		quayAPIToken:           os.Getenv("QUAY_API_TOKEN"),
		quayFederatedResource:  os.Getenv("QUAY_FEDERATED_RESOURCE"),
		quayFederatedTokenFile: os.Getenv("AZURE_FEDERATED_TOKEN_FILE"),
		appRoleID:              os.Getenv("AZURE_APP_ROLE_ID"),
		pollInterval:           defaultPollInterval,
	}

	if cfg.quayAPIURL == "" {
		return cfg, errRequiredEnv("QUAY_API_URL")
	}
	if cfg.quayAPIToken == "" && cfg.quayFederatedResource == "" {
		return cfg, errRequiredEnv("QUAY_API_TOKEN or QUAY_FEDERATED_RESOURCE")
	}
	if cfg.quayFederatedResource != "" && cfg.quayFederatedTokenFile == "" {
		return cfg, errRequiredEnv("AZURE_FEDERATED_TOKEN_FILE")
	}
	if cfg.appRoleID == "" {
		return cfg, errRequiredEnv("AZURE_APP_ROLE_ID")
	}

	spEnv := os.Getenv("AZURE_SERVICE_PRINCIPALS")
	if spEnv == "" {
		return cfg, errRequiredEnv("AZURE_SERVICE_PRINCIPALS")
	}
	for _, sp := range strings.Split(spEnv, ",") {
		if trimmed := strings.TrimSpace(sp); trimmed != "" {
			cfg.servicePrincipals = append(cfg.servicePrincipals, trimmed)
		}
	}

	if raw := os.Getenv("QUAY_POLL_INTERVAL"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return cfg, err
		}
		cfg.pollInterval = d
	}

	return cfg, nil
}

func errRequiredEnv(name string) error {
	return &requiredEnvError{name: name}
}

type requiredEnvError struct {
	name string
}

func (e *requiredEnvError) Error() string {
	return e.name + " environment variable not set"
}

func serveMetrics(logger *slog.Logger) {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	if err := http.ListenAndServe(defaultMetricsAddr, mux); err != nil { //nolint:gosec // internal metrics endpoint, no external exposure expected
		logger.Error("metrics server stopped", "error", err)
	}
}

func serveHealth(logger *slog.Logger, status *health.Status) {
	mux := http.NewServeMux()
	mux.Handle("/healthz", status.HealthzHandler())
	mux.Handle("/readyz", status.ReadyzHandler())
	if err := http.ListenAndServe(defaultHealthAddr, mux); err != nil { //nolint:gosec // internal health endpoint, no external exposure expected
		logger.Error("health server stopped", "error", err)
	}
}
