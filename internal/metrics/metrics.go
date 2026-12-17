// Package metrics defines the Prometheus metrics exported by the controller.
package metrics

import "github.com/prometheus/client_golang/prometheus"

var (
	// ReconcileTotal counts reconcile passes by outcome ("success"/"error").
	ReconcileTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "azure_quay_role_assigner_reconcile_total",
		Help: "Total number of reconcile passes, by outcome.",
	}, []string{"outcome"})

	// ReconcileDurationSeconds observes how long each reconcile pass took.
	ReconcileDurationSeconds = prometheus.NewHistogram(prometheus.HistogramOpts{
		Name: "azure_quay_role_assigner_reconcile_duration_seconds",
		Help: "Duration of each reconcile pass in seconds.",
	})

	// LastSuccessfulReconcileTimestampSeconds is the unix timestamp of the
	// most recent successful reconcile pass.
	LastSuccessfulReconcileTimestampSeconds = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "azure_quay_role_assigner_last_successful_reconcile_timestamp_seconds",
		Help: "Unix timestamp of the last successful reconcile pass.",
	})

	// GroupsDesired is the number of Entra group IDs found via valid Quay
	// team names in the most recent pass.
	GroupsDesired = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "azure_quay_role_assigner_groups_desired",
		Help: "Number of Entra group IDs desired, based on valid Quay team names.",
	})

	// AssignmentOperationsTotal counts app role assignment create/remove
	// operations by outcome.
	AssignmentOperationsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "azure_quay_role_assigner_assignment_operations_total",
		Help: "Total number of app role assignment operations, by operation and outcome.",
	}, []string{"operation", "outcome"})

	// QuayRequestsTotal counts Quay API requests by endpoint and outcome.
	QuayRequestsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "azure_quay_role_assigner_quay_requests_total",
		Help: "Total number of Quay API requests, by endpoint and outcome.",
	}, []string{"endpoint", "outcome"})
)

func init() {
	prometheus.MustRegister(
		ReconcileTotal,
		ReconcileDurationSeconds,
		LastSuccessfulReconcileTimestampSeconds,
		GroupsDesired,
		AssignmentOperationsTotal,
		QuayRequestsTotal,
	)
}
