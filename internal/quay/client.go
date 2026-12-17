// Package quay provides a thin REST client for the subset of the Quay API
// this controller needs: listing organizations and their teams. It does not
// read or sync team membership; that remains entirely Quay's concern.
package quay

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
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
	tokenFile  string
	resource   string
	httpClient *http.Client
	tokenMu    sync.Mutex
	exchanged  exchangedToken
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

// NewFederatedClient creates a Quay client that exchanges a projected
// workload-identity JWT for a short-lived Quay robot token.
func NewFederatedClient(baseURL, resource, tokenFile string) *Client {
	client := NewClient(baseURL, "")
	client.resource = resource
	client.tokenFile = tokenFile
	return client
}

type exchangedToken struct {
	value     string
	expiresAt time.Time
}

func (c *Client) bearerToken(ctx context.Context) (string, error) {
	if c.token != "" {
		return c.token, nil
	}
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if c.exchanged.value != "" && time.Until(c.exchanged.expiresAt) > time.Minute {
		return c.exchanged.value, nil
	}
	subjectToken, err := os.ReadFile(c.tokenFile)
	if err != nil {
		return "", fmt.Errorf("reading workload identity token: %w", err)
	}
	parsed, err := url.Parse(c.baseURL)
	if err != nil {
		return "", fmt.Errorf("parsing Quay API URL: %w", err)
	}
	parsed.Path = strings.TrimSuffix(parsed.Path, "/api/v1") + "/sts/token"
	form := url.Values{
		"grant_type":           {"urn:ietf:params:oauth:grant-type:token-exchange"},
		"subject_token":        {strings.TrimSpace(string(subjectToken))},
		"subject_token_type":   {"urn:ietf:params:oauth:token-type:jwt"},
		"requested_token_type": {"urn:ietf:params:oauth:token-type:access_token"},
		"resource":             {c.resource},
		"scope":                {"super:user"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, parsed.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("building Quay token exchange request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("exchanging workload identity token with Quay: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Quay token exchange returned status %d", resp.StatusCode)
	}
	var response struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		return "", fmt.Errorf("decoding Quay token exchange response: %w", err)
	}
	if response.AccessToken == "" {
		return "", fmt.Errorf("Quay token exchange returned no access token")
	}
	c.exchanged = exchangedToken{
		value:     response.AccessToken,
		expiresAt: time.Now().Add(time.Duration(response.ExpiresIn) * time.Second),
	}
	return c.exchanged.value, nil
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("building request for %s: %w", path, err)
	}
	token, err := c.bearerToken(ctx)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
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
