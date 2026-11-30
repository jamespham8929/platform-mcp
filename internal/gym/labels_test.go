package gym

import (
	"testing"

	"github.com/jamespham8929/platform-mcp/internal/agent"
	"github.com/jamespham8929/platform-mcp/internal/eval"
	"github.com/stretchr/testify/assert"
)

func TestLabelsMarkWhatTheGraderAccepts(t *testing.T) {
	recs := []Loaded{
		{Recording: Recording{
			Definition: Definition{Name: "inventory-latency"},
			Truth: Truth{
				Service: "inventory",
				Accept:  []Rule{{Source: "metric_anomaly", Service: "inventory"}},
			},
		}},
		{Recording: Recording{
			Definition: Definition{Name: "checkout-bad-deploy", Group: GroupHeldOut},
			Truth:      Truth{Service: "checkout", Accept: []Rule{{Change: "bad", EvidenceID: "event:deploy-checkout-1"}}},
		}},
		{Recording: Recording{Definition: Definition{Name: "broken"}}},
	}
	graded := []eval.Graded{
		{Scenario: "inventory-latency", Result: &agent.Result{Evidence: map[string]agent.Evidence{
			"event:anomaly:mean_latency:frontend:1":           {Source: "metric_anomaly", Service: "frontend"},
			"event:anomaly:upstream_mean_latency:inventory:1": {Source: "metric_anomaly", Service: "inventory"},
			"event:deploy-recommendations-2":                  {Source: "deploy", Service: "recommendations"},
		}}},
		{Scenario: "checkout-bad-deploy", Result: &agent.Result{Evidence: map[string]agent.Evidence{
			"event:deploy-checkout-1": {Source: "deploy", Service: "checkout"},
			"event:flag-inventory-3":  {Source: "feature_flag", Service: "inventory"},
			// A cause entry carries an ID but says nothing about the event.
			"event:unknown": {},
		}}},
		{Scenario: "broken", Error: "prometheus did not get ready"},
	}

	got := Labels(recs, graded)
	assert.Equal(t, LabeledRunsSchema, got.Schema)
	assert.Equal(t, []LabeledRun{
		{ID: "inventory-latency", Group: GroupTuning, Events: []LabeledEvent{
			{ID: "anomaly:mean_latency:frontend:1", Source: "metric_anomaly", Service: "frontend"},
			{ID: "anomaly:upstream_mean_latency:inventory:1", Source: "metric_anomaly", Service: "inventory", Cause: true},
			{ID: "deploy-recommendations-2", Source: "deploy", Service: "recommendations"},
		}},
		{ID: "checkout-bad-deploy", Group: GroupHeldOut, Events: []LabeledEvent{
			{ID: "deploy-checkout-1", Source: "deploy", Service: "checkout", Cause: true},
			{ID: "flag-inventory-3", Source: "feature_flag", Service: "inventory"},
		}},
	}, got.Runs, "a failed replay is left out, and so is evidence with no source")
}
