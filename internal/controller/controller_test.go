package controller

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/dronenb/azure-quay-role-assigner/internal/health"
	"github.com/dronenb/azure-quay-role-assigner/internal/quay"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeQuay struct {
	orgs  []quay.Organization
	teams map[string][]quay.Team
	err   error
}

func (f *fakeQuay) ListOrganizations(_ context.Context) ([]quay.Organization, error) {
	return f.orgs, f.err
}

func (f *fakeQuay) ListTeams(_ context.Context, orgName string) ([]quay.Team, error) {
	return f.teams[orgName], nil
}

type fakeAzure struct {
	existingGroups map[string]bool
	assignments    map[string]map[string]string // sp -> groupID -> assignmentID
}

func newFakeAzure() *fakeAzure {
	return &fakeAzure{
		existingGroups: map[string]bool{},
		assignments:    map[string]map[string]string{"sp-1": {}},
	}
}

func (f *fakeAzure) GroupExists(_ context.Context, groupID string) (bool, error) {
	return f.existingGroups[groupID], nil
}

func (f *fakeAzure) CurrentAssignments(_ context.Context) (map[string]map[string]string, error) {
	out := make(map[string]map[string]string, len(f.assignments))
	for sp, byGroup := range f.assignments {
		copied := make(map[string]string, len(byGroup))
		for k, v := range byGroup {
			copied[k] = v
		}
		out[sp] = copied
	}
	return out, nil
}

func (f *fakeAzure) EnsureAssigned(_ context.Context, groupID string, _ map[string]map[string]string) error {
	f.assignments["sp-1"][groupID] = groupID + "-assignment"
	return nil
}

func (f *fakeAzure) RemoveAssignment(_ context.Context, groupID string, _ map[string]map[string]string) error {
	delete(f.assignments["sp-1"], groupID)
	return nil
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestReconcileAssignsValidGroupsOnly(t *testing.T) {
	validGroup := "f47ac10b-58cc-4372-a567-0e02b2c3d479"
	q := &fakeQuay{
		orgs: []quay.Organization{{Name: "org-a"}},
		teams: map[string][]quay.Team{
			"org-a": {
				{Name: validGroup},
				{Name: "owners"}, // not UUID-shaped, ignored
				{Name: "00000000-0000-0000-0000-000000000000"}, // UUID-shaped but doesn't exist in Entra
			},
		},
	}
	az := newFakeAzure()
	az.existingGroups[validGroup] = true

	status := health.NewStatus(time.Minute, time.Minute)
	c := New(q, az, status, discardLogger(), time.Hour)

	err := c.reconcile(context.Background())
	require.NoError(t, err)

	assert.Contains(t, az.assignments["sp-1"], validGroup)
	assert.NotContains(t, az.assignments["sp-1"], "owners")
	assert.NotContains(t, az.assignments["sp-1"], "00000000-0000-0000-0000-000000000000")
}

func TestReconcileRemovesStaleAssignments(t *testing.T) {
	staleGroup := "f47ac10b-58cc-4372-a567-0e02b2c3d479"
	q := &fakeQuay{orgs: nil}
	az := newFakeAzure()
	az.assignments["sp-1"][staleGroup] = "old-assignment"

	status := health.NewStatus(time.Minute, time.Minute)
	c := New(q, az, status, discardLogger(), time.Hour)

	err := c.reconcile(context.Background())
	require.NoError(t, err)

	assert.NotContains(t, az.assignments["sp-1"], staleGroup)
}

func TestReconcileOnceUpdatesStatus(t *testing.T) {
	q := &fakeQuay{}
	az := newFakeAzure()
	status := health.NewStatus(time.Minute, time.Minute)
	c := New(q, az, status, discardLogger(), time.Hour)

	c.reconcileOnce(context.Background())

	assert.True(t, status.Alive())
	assert.True(t, status.Ready())
}
