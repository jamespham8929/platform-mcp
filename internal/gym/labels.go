package gym

import (
	"slices"

	"github.com/jamespham8929/platform-mcp/internal/agent"
	"github.com/jamespham8929/platform-mcp/internal/eval"
)

// LabeledRunsSchema is incident-cli's labeled runs format. Its
// `incident priors fit` learns the type priors from it.
const LabeledRunsSchema = "incident-cli/labeled-runs/v1"

// LabeledRuns is the file `gym replay --labels` writes.
type LabeledRuns struct {
	Schema string       `json:"schema"`
	Runs   []LabeledRun `json:"runs"`
}

// LabeledRun is one recording, with every candidate the investigate tool
// returned for it.
type LabeledRun struct {
	ID     string         `json:"id"`
	Group  string         `json:"group,omitempty"`
	Events []LabeledEvent `json:"events"`
}

// LabeledEvent is one candidate, and whether it was the planted cause.
type LabeledEvent struct {
	ID      string `json:"id"`
	Source  string `json:"source"`
	Service string `json:"service,omitempty"`
	Cause   bool   `json:"cause"`
}

// Labels marks each candidate the investigate tool returned with the rule
// the grader uses. So a candidate is a cause exactly when citing it would
// count as right. A recording that failed to replay is left out.
//
// The labels come from what the investigator saw. Only the baseline sees
// every candidate, so only its replays should be labeled.
func Labels(recs []Loaded, graded []eval.Graded) LabeledRuns {
	byName := map[string]Loaded{}
	for _, r := range recs {
		byName[r.Definition.Name] = r
	}
	out := LabeledRuns{Schema: LabeledRunsSchema, Runs: []LabeledRun{}}
	for _, g := range graded {
		rec, ok := byName[g.Scenario]
		if !ok || g.Error != "" || g.Result == nil {
			continue
		}
		group := rec.Definition.Group
		if group == "" {
			group = GroupTuning
		}
		run := LabeledRun{ID: g.Scenario, Group: group, Events: []LabeledEvent{}}
		ids := make([]string, 0, len(g.Result.Evidence))
		for id := range g.Result.Evidence {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			ev := g.Result.Evidence[id]
			if ev.Source == "" {
				continue
			}
			run.Events = append(run.Events, LabeledEvent{
				ID:      agent.UnderlyingID(id),
				Source:  ev.Source,
				Service: ev.Service,
				Cause:   rec.Truth.Matches(id, ev),
			})
		}
		out.Runs = append(out.Runs, run)
	}
	return out
}
