// Package quay provides a thin REST client for the subset of the Quay API
// this controller needs: listing organizations and their teams. It does not
// read or sync team membership; that remains entirely Quay's concern.
package quay

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Organization is a Quay organization as returned by
// GET /api/v1/superuser/organizations.
type Organization struct {
	Name string `json:"name"`
}

// Team is a Quay team as returned by GET /api/v1/organization/{orgname}/teams.
type Team struct {
	Name string `json:"name"`
}

type organizationsResponse struct {
	Organizations []Organization `json:"organizations"`
}

type organizationResponse struct {
	Teams map[string]Team `json:"teams"`
}

// Client talks to the Quay REST API using a token with global read-only
// superuser access, so it can enumerate every organization without being a
// member of each org's admin team.
type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
}

// NewClient creates a Quay API client. baseURL should be the API root, e.g.
// "https://quay.example.com/api/v1".
func NewClient(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimSuffix(baseURL, "/"),
		token:   token,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("building request for %s: %w", path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("requesting %s: %w", path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d from %s", resp.StatusCode, path)
	}

	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decoding response from %s: %w", path, err)
	}
	return nil
}

// ListOrganizations returns every organization on the Quay instance.
func (c *Client) ListOrganizations(ctx context.Context) ([]Organization, error) {
	var out organizationsResponse
	if err := c.get(ctx, "/superuser/organizations", &out); err != nil {
		return nil, fmt.Errorf("listing organizations: %w", err)
	}
	return out.Organizations, nil
}

// ListTeams returns every team in the given organization.
func (c *Client) ListTeams(ctx context.Context, orgName string) ([]Team, error) {
	var out organizationResponse
	// Quay returns the organization's teams as a map in the organization
	// resource. There is no /organization/{org}/teams endpoint in API v1.
	path := fmt.Sprintf("/organization/%s", orgName)
	if err := c.get(ctx, path, &out); err != nil {
		return nil, fmt.Errorf("listing teams for org %q: %w", orgName, err)
	}

	teams := make([]Team, 0, len(out.Teams))
	for name := range out.Teams {
		teams = append(teams, Team{Name: name})
	}
	return teams, nil
}
