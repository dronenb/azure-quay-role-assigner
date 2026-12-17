package quay

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestListOrganizations(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/superuser/organizations", r.URL.Path)
		assert.Equal(t, "Bearer test-token", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"organizations": []map[string]string{
				{"name": "org-a"},
				{"name": "org-b"},
			},
		})
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "test-token")
	orgs, err := client.ListOrganizations(context.Background())
	require.NoError(t, err)
	require.Len(t, orgs, 2)
	assert.Equal(t, "org-a", orgs[0].Name)
	assert.Equal(t, "org-b", orgs[1].Name)
}

func TestListTeams(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/organization/my-org/teams", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"teams": map[string]any{
				"f47ac10b-58cc-4372-a567-0e02b2c3d479": map[string]string{"name": "f47ac10b-58cc-4372-a567-0e02b2c3d479"},
				"owners":                               map[string]string{"name": "owners"},
			},
		})
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "test-token")
	teams, err := client.ListTeams(context.Background(), "my-org")
	require.NoError(t, err)
	require.Len(t, teams, 2)
}

func TestListOrganizationsErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "bad-token")
	_, err := client.ListOrganizations(context.Background())
	require.Error(t, err)
}
