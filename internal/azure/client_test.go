package azure

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoftgraph/msgraph-sdk-go/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeGraphClient struct {
	groups      map[string]bool
	assignments map[string]map[string]string // servicePrincipalID -> groupID -> assignmentID
	createErr   error
	nextID      int
}

func newFakeGraphClient() *fakeGraphClient {
	return &fakeGraphClient{
		groups:      map[string]bool{},
		assignments: map[string]map[string]string{},
	}
}

func (f *fakeGraphClient) GetGroup(_ context.Context, groupID string) (models.Groupable, error) {
	if !f.groups[groupID] {
		return nil, assert.AnError
	}
	g := models.NewGroup()
	id := groupID
	g.SetId(&id)
	return g, nil
}

func (f *fakeGraphClient) ListAppRoleAssignments(_ context.Context, servicePrincipalID string) ([]models.AppRoleAssignmentable, error) {
	var out []models.AppRoleAssignmentable
	for groupID, assignmentID := range f.assignments[servicePrincipalID] {
		a := models.NewAppRoleAssignment()
		id := assignmentID
		a.SetId(&id)
		gid := uuid.MustParse(groupID)
		a.SetPrincipalId(&gid)
		rid := uuid.MustParse(testAppRoleID)
		a.SetAppRoleId(&rid)
		out = append(out, a)
	}
	return out, nil
}

func (f *fakeGraphClient) CreateAppRoleAssignment(_ context.Context, servicePrincipalID, groupID, _ string) error {
	if f.createErr != nil {
		return f.createErr
	}
	if f.assignments[servicePrincipalID] == nil {
		f.assignments[servicePrincipalID] = map[string]string{}
	}
	f.nextID++
	f.assignments[servicePrincipalID][groupID] = uuid.New().String()
	return nil
}

func (f *fakeGraphClient) DeleteAppRoleAssignment(_ context.Context, servicePrincipalID, assignmentID string) error {
	for groupID, id := range f.assignments[servicePrincipalID] {
		if id == assignmentID {
			delete(f.assignments[servicePrincipalID], groupID)
			return nil
		}
	}
	return nil
}

const testAppRoleID = "11111111-1111-1111-1111-111111111111"

func TestGroupExists(t *testing.T) {
	fake := newFakeGraphClient()
	groupID := "f47ac10b-58cc-4372-a567-0e02b2c3d479"
	fake.groups[groupID] = true

	client, err := NewClientWithGraph(context.Background(), fake, []string{"sp-1"}, testAppRoleID)
	require.NoError(t, err)

	exists, err := client.GroupExists(context.Background(), groupID)
	require.NoError(t, err)
	assert.True(t, exists)

	exists, err = client.GroupExists(context.Background(), "f47ac10b-58cc-4372-a567-0e02b2c3d400")
	require.NoError(t, err)
	assert.False(t, exists)
}

func TestEnsureAndRemoveAssignment(t *testing.T) {
	fake := newFakeGraphClient()
	groupID := "f47ac10b-58cc-4372-a567-0e02b2c3d479"

	client, err := NewClientWithGraph(context.Background(), fake, []string{"sp-1"}, testAppRoleID)
	require.NoError(t, err)

	ctx := context.Background()
	current, err := client.CurrentAssignments(ctx)
	require.NoError(t, err)
	assert.Empty(t, current["sp-1"])

	require.NoError(t, client.EnsureAssigned(ctx, groupID, current))

	current, err = client.CurrentAssignments(ctx)
	require.NoError(t, err)
	assert.Contains(t, current["sp-1"], groupID)

	require.NoError(t, client.RemoveAssignment(ctx, groupID, current))

	current, err = client.CurrentAssignments(ctx)
	require.NoError(t, err)
	assert.NotContains(t, current["sp-1"], groupID)
}

func TestNewClientWithGraphValidation(t *testing.T) {
	fake := newFakeGraphClient()

	_, err := NewClientWithGraph(context.Background(), fake, nil, testAppRoleID)
	require.Error(t, err)

	_, err = NewClientWithGraph(context.Background(), fake, []string{"sp-1"}, "")
	require.Error(t, err)
}
