package e2e

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/dronenb/azure-quay-role-assigner/internal/azure"
	"github.com/dronenb/azure-quay-role-assigner/internal/controller"
	"github.com/dronenb/azure-quay-role-assigner/internal/health"
	"github.com/dronenb/azure-quay-role-assigner/internal/quay"
	"github.com/stretchr/testify/require"
)

func TestControllerAgainstQuayAndAzure(t *testing.T) {
	if os.Getenv("RUN_E2E") != "true" {
		t.Skip("set RUN_E2E=true to run against real Quay and Microsoft Graph")
	}

	quayURL := requiredEnv(t, "QUAY_API_URL")
	quayToken := requiredEnv(t, "QUAY_API_TOKEN")
	primary := requiredEnv(t, "TEST_GROUP_PRIMARY_ID")
	secondary := requiredEnv(t, "TEST_GROUP_SECONDARY_ID")
	servicePrincipal := requiredEnv(t, "AZURE_SERVICE_PRINCIPALS")
	appRoleID := requiredEnv(t, "AZURE_APP_ROLE_ID")
	org := os.Getenv("QUAY_ORG")
	if org == "" {
		org = "e2e-org"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	quayClient := quay.NewClient(quayURL, quayToken)
	azureClient, err := azure.NewClient(ctx, []string{servicePrincipal}, appRoleID)
	require.NoError(t, err)

	status := health.NewStatus(time.Minute, time.Minute)
	c := controller.New(quayClient, azureClient, status, slog.New(slog.NewTextHandler(io.Discard, nil)), time.Minute)

	require.NoError(t, c.ReconcileOnce(ctx))
	assertAssignment(t, ctx, azureClient, servicePrincipal, primary, true)
	assertAssignment(t, ctx, azureClient, servicePrincipal, secondary, true)

	deleteTeam(t, quayURL, quayToken, org, secondary)
	require.NoError(t, c.ReconcileOnce(ctx))
	assertAssignment(t, ctx, azureClient, servicePrincipal, primary, true)
	assertAssignment(t, ctx, azureClient, servicePrincipal, secondary, false)
}

func requiredEnv(t *testing.T, name string) string {
	t.Helper()
	value := os.Getenv(name)
	require.NotEmpty(t, value, "%s must be set", name)
	return value
}

func assertAssignment(t *testing.T, ctx context.Context, client *azure.Client, servicePrincipal, groupID string, want bool) {
	t.Helper()
	assignments, err := client.CurrentAssignments(ctx)
	require.NoError(t, err)
	_, got := assignments[servicePrincipal][groupID]
	if want {
		require.True(t, got, "expected assignment for group %s", groupID)
	} else {
		require.False(t, got, "did not expect assignment for group %s", groupID)
	}
}

func deleteTeam(t *testing.T, baseURL, token, org, team string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/organization/%s/team/%s", baseURL, org, team), nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
}
