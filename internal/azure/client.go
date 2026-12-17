// Package azure wraps Microsoft Graph operations used by the controller:
// confirming a group exists and ensuring/removing app role assignments on
// the configured service principal(s).
package azure

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/google/uuid"
	msgraphsdk "github.com/microsoftgraph/msgraph-sdk-go"
	"github.com/microsoftgraph/msgraph-sdk-go/models"
)

var errAssignmentAlreadyExists = errors.New("assignment already exists")

// GraphClient is the subset of msgraph-sdk-go operations this package needs,
// so tests can substitute a fake implementation.
type GraphClient interface {
	GetGroup(ctx context.Context, groupID string) (models.Groupable, error)
	ListAppRoleAssignments(ctx context.Context, servicePrincipalID string) ([]models.AppRoleAssignmentable, error)
	CreateAppRoleAssignment(ctx context.Context, servicePrincipalID, groupID, appRoleID string) error
	DeleteAppRoleAssignment(ctx context.Context, servicePrincipalID, assignmentID string) error
}

// Client manages Entra group app role assignments for a set of service
// principals.
type Client struct {
	graph             GraphClient
	servicePrincipals []string
	appRoleID         string

	mu         sync.RWMutex
	groupCache map[string]models.Groupable
}

// NewClient creates a Client using DefaultAzureCredential (Workload
// Identity, federated credentials, client secret, or managed identity,
// whichever is available in the environment).
func NewClient(ctx context.Context, servicePrincipals []string, appRoleID string) (*Client, error) {
	cred, err := azidentity.NewDefaultAzureCredential(nil)
	if err != nil {
		return nil, fmt.Errorf("creating credential: %w", err)
	}

	graphClient, err := msgraphsdk.NewGraphServiceClientWithCredentials(cred, []string{"https://graph.microsoft.com/.default"})
	if err != nil {
		return nil, fmt.Errorf("creating graph client: %w", err)
	}

	return NewClientWithGraph(ctx, &sdkGraphClient{client: graphClient}, servicePrincipals, appRoleID)
}

// NewClientWithGraph creates a Client with an explicit GraphClient
// implementation, primarily for tests.
func NewClientWithGraph(_ context.Context, graph GraphClient, servicePrincipals []string, appRoleID string) (*Client, error) {
	if len(servicePrincipals) == 0 {
		return nil, fmt.Errorf("at least one service principal is required")
	}
	if appRoleID == "" {
		return nil, fmt.Errorf("app role ID is required")
	}
	return &Client{
		graph:             graph,
		servicePrincipals: servicePrincipals,
		appRoleID:         appRoleID,
		groupCache:        make(map[string]models.Groupable),
	}, nil
}

// GroupExists confirms a group Object ID refers to a real Entra group.
func (c *Client) GroupExists(ctx context.Context, groupID string) (bool, error) {
	c.mu.RLock()
	if _, ok := c.groupCache[groupID]; ok {
		c.mu.RUnlock()
		return true, nil
	}
	c.mu.RUnlock()

	group, err := c.graph.GetGroup(ctx, groupID)
	if err != nil {
		// A missing group and transient lookup failures are both treated as
		// "doesn't exist yet"; the next poll retries the lookup.
		return false, nil //nolint:nilerr
	}
	if group == nil {
		return false, nil
	}

	c.mu.Lock()
	c.groupCache[groupID] = group
	c.mu.Unlock()
	return true, nil
}

// CurrentAssignments returns the group Object IDs currently app-role-assigned
// to the configured service principals, keyed by service principal ID.
func (c *Client) CurrentAssignments(ctx context.Context) (map[string]map[string]string, error) {
	result := make(map[string]map[string]string, len(c.servicePrincipals))
	for _, sp := range c.servicePrincipals {
		assignments, err := c.graph.ListAppRoleAssignments(ctx, sp)
		if err != nil {
			return nil, fmt.Errorf("listing app role assignments for %q: %w", sp, err)
		}
		byGroup := make(map[string]string, len(assignments))
		for _, a := range assignments {
			if a == nil || a.GetPrincipalId() == nil || a.GetId() == nil {
				continue
			}
			if a.GetAppRoleId() == nil || a.GetAppRoleId().String() != c.appRoleID {
				continue
			}
			byGroup[a.GetPrincipalId().String()] = *a.GetId()
		}
		result[sp] = byGroup
	}
	return result, nil
}

// EnsureAssigned creates an app role assignment for groupID on every
// configured service principal that doesn't already have one.
func (c *Client) EnsureAssigned(ctx context.Context, groupID string, current map[string]map[string]string) error {
	for _, sp := range c.servicePrincipals {
		if _, ok := current[sp][groupID]; ok {
			continue
		}
		if err := c.graph.CreateAppRoleAssignment(ctx, sp, groupID, c.appRoleID); err != nil {
			if errors.Is(err, errAssignmentAlreadyExists) {
				continue
			}
			return fmt.Errorf("assigning group %q to service principal %q: %w", groupID, sp, err)
		}
	}
	return nil
}

// RemoveAssignment deletes the app role assignment for groupID on every
// configured service principal that currently has one.
func (c *Client) RemoveAssignment(ctx context.Context, groupID string, current map[string]map[string]string) error {
	for _, sp := range c.servicePrincipals {
		assignmentID, ok := current[sp][groupID]
		if !ok {
			continue
		}
		if err := c.graph.DeleteAppRoleAssignment(ctx, sp, assignmentID); err != nil {
			return fmt.Errorf("removing assignment %q for group %q from service principal %q: %w", assignmentID, groupID, sp, err)
		}
	}
	return nil
}

// sdkGraphClient adapts msgraph-sdk-go's GraphServiceClient to the GraphClient
// interface.
type sdkGraphClient struct {
	client *msgraphsdk.GraphServiceClient
}

func (s *sdkGraphClient) GetGroup(ctx context.Context, groupID string) (models.Groupable, error) {
	group, err := s.client.Groups().ByGroupId(groupID).Get(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("getting group %q: %w", groupID, err)
	}
	return group, nil
}

func (s *sdkGraphClient) ListAppRoleAssignments(ctx context.Context, servicePrincipalID string) ([]models.AppRoleAssignmentable, error) {
	resp, err := s.client.ServicePrincipals().ByServicePrincipalId(servicePrincipalID).AppRoleAssignedTo().Get(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("listing app role assignments for %q: %w", servicePrincipalID, err)
	}
	if resp == nil {
		return nil, nil
	}
	return resp.GetValue(), nil
}

func (s *sdkGraphClient) CreateAppRoleAssignment(ctx context.Context, servicePrincipalID, groupID, appRoleID string) error {
	appRoleUUID, err := uuid.Parse(appRoleID)
	if err != nil {
		return fmt.Errorf("parsing app role ID %q: %w", appRoleID, err)
	}
	spUUID, err := uuid.Parse(servicePrincipalID)
	if err != nil {
		return fmt.Errorf("parsing service principal ID %q: %w", servicePrincipalID, err)
	}

	assignment := models.NewAppRoleAssignment()
	groupUUID, err := uuid.Parse(groupID)
	if err != nil {
		return fmt.Errorf("parsing group ID %q: %w", groupID, err)
	}
	assignment.SetPrincipalId(&groupUUID)
	assignment.SetResourceId(&spUUID)
	assignment.SetAppRoleId(&appRoleUUID)

	// App-role assignments are created on the resource service principal's
	// appRoleAssignedTo collection. The group endpoint is for assignments
	// granted to the group, which is the inverse relationship.
	_, err = s.client.ServicePrincipals().ByServicePrincipalId(servicePrincipalID).AppRoleAssignedTo().Post(ctx, assignment, nil)
	if err != nil {
		return fmt.Errorf("creating app role assignment: %w", err)
	}
	return nil
}

func (s *sdkGraphClient) DeleteAppRoleAssignment(ctx context.Context, servicePrincipalID, assignmentID string) error {
	err := s.client.ServicePrincipals().ByServicePrincipalId(servicePrincipalID).AppRoleAssignedTo().ByAppRoleAssignmentId(assignmentID).Delete(ctx, nil)
	if err != nil {
		return fmt.Errorf("deleting app role assignment %q: %w", assignmentID, err)
	}
	return nil
}
