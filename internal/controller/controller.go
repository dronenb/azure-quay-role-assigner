// Package controller implements the reconcile loop: poll Quay for
// organizations and teams, validate team names as Entra group Object IDs,
// and ensure Entra app role assignments match exactly.
package controller

import (
	"context"
	"log/slog"
	"time"

	"github.com/dronenb/azure-quay-role-assigner/internal/health"
	"github.com/dronenb/azure-quay-role-assigner/internal/metrics"
	"github.com/dronenb/azure-quay-role-assigner/internal/quay"
)

// QuayLister is the subset of the Quay client this package needs.
type QuayLister interface {
	ListOrganizations(ctx context.Context) ([]quay.Organization, error)
	ListTeams(ctx context.Context, orgName string) ([]quay.Team, error)
}

// AzureReconciler is the subset of the Azure client this package needs.
type AzureReconciler interface {
	GroupExists(ctx context.Context, groupID string) (bool, error)
	CurrentAssignments(ctx context.Context) (map[string]map[string]string, error)
	EnsureAssigned(ctx context.Context, groupID string, current map[string]map[string]string) error
	RemoveAssignment(ctx context.Context, groupID string, current map[string]map[string]string) error
}

// Controller runs the poll/reconcile loop.
type Controller struct {
	quay   QuayLister
	azure  AzureReconciler
	status *health.Status
	logger *slog.Logger

	pollInterval time.Duration
}

// New creates a Controller.
func New(quayClient QuayLister, azureClient AzureReconciler, status *health.Status, logger *slog.Logger, pollInterval time.Duration) *Controller {
	return &Controller{
		quay:         quayClient,
		azure:        azureClient,
		status:       status,
		logger:       logger,
		pollInterval: pollInterval,
	}
}

// Run blocks, reconciling on an interval until ctx is cancelled.
func (c *Controller) Run(ctx context.Context) {
	ticker := time.NewTicker(c.pollInterval)
	defer ticker.Stop()

	c.reconcileOnce(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.reconcileOnce(ctx)
		}
	}
}

// ReconcileOnce runs one full reconciliation pass. It is exported so
// integration tests and embedders can trigger deterministic passes without
// waiting for the polling ticker.
func (c *Controller) ReconcileOnce(ctx context.Context) error {
	c.status.Heartbeat()
	start := time.Now()

	err := c.reconcile(ctx)
	metrics.ReconcileDurationSeconds.Observe(time.Since(start).Seconds())
	if err != nil {
		metrics.ReconcileTotal.WithLabelValues("error").Inc()
		c.status.RecordResult(false)
		return err
	}

	metrics.ReconcileTotal.WithLabelValues("success").Inc()
	metrics.LastSuccessfulReconcileTimestampSeconds.SetToCurrentTime()
	c.status.RecordResult(true)
	return nil
}

func (c *Controller) reconcileOnce(ctx context.Context) {
	err := c.ReconcileOnce(ctx)
	if err != nil {
		c.logger.Error("reconcile failed", "error", err)
		return
	}
}

// reconcile performs a single full pass: discover desired groups from Quay,
// validate them, and ensure Entra assignments match.
func (c *Controller) reconcile(ctx context.Context) error {
	desired, err := c.desiredGroups(ctx)
	if err != nil {
		return err
	}
	metrics.GroupsDesired.Set(float64(len(desired)))

	current, err := c.azure.CurrentAssignments(ctx)
	if err != nil {
		return err
	}

	// Ensure every desired group is assigned.
	for groupID := range desired {
		if err := c.azure.EnsureAssigned(ctx, groupID, current); err != nil {
			c.logger.Error("failed to ensure assignment", "group", groupID, "error", err)
			metrics.AssignmentOperationsTotal.WithLabelValues("assign", "error").Inc()
			continue
		}
		metrics.AssignmentOperationsTotal.WithLabelValues("assign", "success").Inc()
	}

	// Remove assignments for groups no longer backed by any Quay team.
	assignedGroups := map[string]struct{}{}
	for _, byGroup := range current {
		for groupID := range byGroup {
			assignedGroups[groupID] = struct{}{}
		}
	}
	for groupID := range assignedGroups {
		if _, ok := desired[groupID]; ok {
			continue
		}
		if err := c.azure.RemoveAssignment(ctx, groupID, current); err != nil {
			c.logger.Error("failed to remove stale assignment", "group", groupID, "error", err)
			metrics.AssignmentOperationsTotal.WithLabelValues("remove", "error").Inc()
			continue
		}
		metrics.AssignmentOperationsTotal.WithLabelValues("remove", "success").Inc()
	}

	return nil
}

// desiredGroups discovers every Quay team name across every organization,
// keeping only those shaped like Entra group Object IDs that also exist in
// Entra.
func (c *Controller) desiredGroups(ctx context.Context) (map[string]struct{}, error) {
	orgs, err := c.quay.ListOrganizations(ctx)
	if err != nil {
		metrics.QuayRequestsTotal.WithLabelValues("list_organizations", "error").Inc()
		return nil, err
	}
	metrics.QuayRequestsTotal.WithLabelValues("list_organizations", "success").Inc()

	desired := make(map[string]struct{})
	for _, org := range orgs {
		teams, err := c.quay.ListTeams(ctx, org.Name)
		if err != nil {
			metrics.QuayRequestsTotal.WithLabelValues("list_teams", "error").Inc()
			return nil, err
		}
		metrics.QuayRequestsTotal.WithLabelValues("list_teams", "success").Inc()

		for _, team := range teams {
			if !quay.IsEntraGroupID(team.Name) {
				continue
			}
			exists, err := c.azure.GroupExists(ctx, team.Name)
			if err != nil {
				return nil, err
			}
			if !exists {
				c.logger.Warn("quay team name looks like a group ID but no such Entra group exists", "group", team.Name, "organization", org.Name)
				continue
			}
			desired[team.Name] = struct{}{}
		}
	}
	return desired, nil
}
