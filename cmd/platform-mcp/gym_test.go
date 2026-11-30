package main

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGymCommandErrors(t *testing.T) {
	ctx := context.Background()
	var out, errOut bytes.Buffer
	cases := map[string]struct {
		args []string
		want string
	}{
		"no subcommand":        {[]string{"gym"}, "record|replay"},
		"unknown subcommand":   {[]string{"gym", "train"}, `unknown gym command "train"`},
		"no scenarios":         {[]string{"gym", "record", "--scenarios", t.TempDir()}, "no scenarios"},
		"unknown scenario":     {[]string{"gym", "record", "--scenarios", "../../gym/scenarios", "--only", "nope"}, `no scenario named "nope"`},
		"no recordings":        {[]string{"gym", "replay", "--recordings", t.TempDir()}, "no recordings"},
		"bad flag":             {[]string{"gym", "replay", "--frobnicate"}, "flag provided but not defined"},
		"unknown investigator": {[]string{"gym", "replay", "--recordings", "../../gym/recordings", "--investigator", "oracle"}, `unknown investigator "oracle"`},
		"labels need baseline": {[]string{"gym", "replay", "--labels", "x.json", "--investigator", "claude"}, "--labels needs --investigator baseline"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if name == "unknown investigator" {
				if _, err := os.Stat("../../gym/recordings"); err != nil {
					t.Skip("no recordings yet")
				}
			}
			assert.ErrorContains(t, run(ctx, tc.args, &out, &errOut), tc.want)
		})
	}
}

// TestGymReplayOfTheCommittedRecordings is the check CI shows as the gym
// scorecard. It runs the real incident-cli and a real Prometheus.
func TestGymReplayOfTheCommittedRecordings(t *testing.T) {
	incident := os.Getenv("INCIDENT_CLI")
	if incident == "" {
		t.Skip("set INCIDENT_CLI to replay the gym recordings")
	}
	for _, bin := range []string{"prometheus", "promtool"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s is not on PATH", bin)
		}
	}
	if _, err := os.Stat("../../gym/recordings"); err != nil {
		t.Skip("no recordings yet")
	}
	results := filepath.Join(t.TempDir(), "results.json")
	labels := filepath.Join(t.TempDir(), "labels.json")
	var out, errOut bytes.Buffer
	err := run(context.Background(), []string{"gym", "replay",
		"--recordings", "../../gym/recordings", "--gym", "../../gym",
		"--incident-cli", incident, "--out", results, "--labels", labels}, &out, &errOut)
	require.NoError(t, err, errOut.String())
	assert.Contains(t, out.String(), "distracted")
	assert.Contains(t, out.String(), "inventory-latency")

	var doc struct {
		Score struct {
			Scenarios        int     `json:"scenarios"`
			Errors           int     `json:"errors"`
			CitationValidity float64 `json:"citation_validity"`
		} `json:"score"`
		Graded []struct {
			Scenario string `json:"scenario"`
			Rank     int    `json:"rank"`
		} `json:"graded"`
	}
	b, err := os.ReadFile(results)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(b, &doc))

	// The README scorecard reports these ranks. The tuning set shaped
	// incident-cli's cascade pass (its ADR 0006). The first held-out set
	// judged that pass (ADR 0004), then shaped the hop check (incident-cli's
	// ADR 0007). Later held-out sets judge the rules they were not written
	// for. If a change to incident-cli moves any rank, update the scorecard
	// and the ADRs with it.
	got := map[string]int{}
	for _, g := range doc.Graded {
		got[g.Scenario] = g.Rank
	}
	assert.Equal(t, gymRanks, got, "the baseline's ranks moved (0 is a miss)")

	// The reason each symptom was scaled down must reach the tool output,
	// because that is what an agent reads.
	assert.True(t, bytes.Contains(b, []byte("explained by anomalies on")), "cascade reasons must reach the MCP tool output")
	assert.True(t, bytes.Contains(b, []byte("adds to mean_latency on both sides of itself")), "the hop check must reach the MCP tool output")
	dirs, err := os.ReadDir("../../gym/recordings")
	require.NoError(t, err)
	assert.Equal(t, len(dirs), doc.Score.Scenarios, "every recording was replayed")
	assert.Zero(t, doc.Score.Errors)
	assert.Equal(t, 1.0, doc.Score.CitationValidity, "the baseline cites only what the tool returned")

	// The committed labels and priors must be what these recordings give.
	// gym/priors-learned.json is fitted on tuning and held-out only, so
	// held-out-2 can test it (incident-cli's ADR 0008).
	assertSameJSON(t, "../../gym/labels.json", labels)
	priors := filepath.Join(t.TempDir(), "priors.json")
	fit, err := exec.Command(incident, "priors", "fit", "--labels", labels,
		"--groups", "tuning,held-out", "--strength", "10", "--out", priors).CombinedOutput()
	require.NoError(t, err, string(fit))
	assert.Contains(t, string(fit), "Fitted 15 runs (groups tuning, held-out)")
	assertSameJSON(t, "../../gym/priors-learned.json", priors)
}

func assertSameJSON(t *testing.T, committed, fresh string) {
	t.Helper()
	read := func(p string) any {
		b, err := os.ReadFile(p)
		require.NoError(t, err)
		var v any
		require.NoError(t, json.Unmarshal(b, &v))
		return v
	}
	assert.Equal(t, read(committed), read(fresh), "%s is out of date", committed)
}

// gymRanks is the rank of the planted cause in the baseline's answer for
// each committed recording. 0 means the cause was not in the top three.
var gymRanks = map[string]int{
	// Tuning.
	"checkout-bad-deploy":                1,
	"checkout-pod-kill":                  1,
	"inventory-latency":                  1,
	"inventory-latency-deploy-after":     1,
	"inventory-pod-kill-frontend-deploy": 1,
	// Held-out.
	"checkout-latency":                         1,
	"checkout-latency-inventory-deploy":        1,
	"checkout-pod-kill-inventory-deploy-after": 1,
	"checkout-timeout-config":                  0,
	"frontend-bad-deploy":                      1,
	"frontend-latency":                         2,
	"inventory-bad-deploy":                     1,
	"inventory-latency-frontend-deploy-after":  1,
	"inventory-latency-inventory-flag":         3,
	"inventory-pod-kill-checkout-flag":         1,
	// Held-out-2, which judges the hop check (ADR 0005).
	"checkout-latency-200ms-inventory-deploy":  1,
	"checkout-latency-checkout-flag":           2,
	"checkout-latency-inventory-deploy-after":  1,
	"checkout-latency-jitter":                  1,
	"checkout-pod-kill-inventory-flag":         1,
	"inventory-latency-600ms-checkout-flag":    1,
	"inventory-latency-jitter-checkout-deploy": 1,
	"inventory-pod-kill-checkout-deploy":       1,
	// Priors. Two changes hit one service, so the type prior decides the
	// rank (ADR 0006). The built-in priors favor a deploy when the changes
	// are 10 seconds apart. At 60 seconds the later change wins. In
	// checkout-bad-config-60s-deploy the errors started before the harmless
	// deploy, so that deploy was scaled down and the cause won.
	"checkout-bad-config-60s-deploy":  1,
	"checkout-bad-deploy-60s-config":  2,
	"checkout-config-10s-bad-deploy":  1,
	"checkout-deploy-10s-bad-config":  2,
	"frontend-config-60s-bad-deploy":  1,
	"frontend-deploy-60s-bad-config":  1,
	"inventory-bad-config-10s-deploy": 2,
	"inventory-bad-deploy-10s-config": 1,
}

// learnedRanks is gymRanks under gym/priors-learned.json. Only the priors
// group moves. The learned priors favor a config change over a deploy by
// enough to outweigh both gaps, so the config change always ranks first.
func learnedRanks() map[string]int {
	ranks := maps.Clone(gymRanks)
	maps.Copy(ranks, map[string]int{
		"checkout-config-10s-bad-deploy":  2,
		"checkout-deploy-10s-bad-config":  1,
		"frontend-config-60s-bad-deploy":  2,
		"inventory-bad-config-10s-deploy": 1,
		"inventory-bad-deploy-10s-config": 2,
	})
	return ranks
}

// TestGymReplayWithLearnedPriors checks the scorecard rows for the priors
// learned on tuning and held-out. No rank moved outside the priors group
// (incident-cli's ADR 0008). Five ranks moved inside it (ADR 0006).
func TestGymReplayWithLearnedPriors(t *testing.T) {
	incident := os.Getenv("INCIDENT_CLI")
	if incident == "" {
		t.Skip("set INCIDENT_CLI to replay the gym recordings")
	}
	for _, bin := range []string{"prometheus", "promtool"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s is not on PATH", bin)
		}
	}
	results := filepath.Join(t.TempDir(), "results.json")
	var out, errOut bytes.Buffer
	err := run(context.Background(), []string{"gym", "replay",
		"--recordings", "../../gym/recordings", "--gym", "../../gym",
		"--incident-cli", incident, "--out", results,
		"--priors", "../../gym/priors-learned.json"}, &out, &errOut)
	require.NoError(t, err, errOut.String())
	assert.Contains(t, out.String(), "baseline (priors priors-learned.json), held-out-2")

	b, err := os.ReadFile(results)
	require.NoError(t, err)
	var doc struct {
		Graded []struct {
			Scenario string `json:"scenario"`
			Rank     int    `json:"rank"`
		} `json:"graded"`
	}
	require.NoError(t, json.Unmarshal(b, &doc))
	got := map[string]int{}
	for _, g := range doc.Graded {
		got[g.Scenario] = g.Rank
	}
	assert.Equal(t, learnedRanks(), got, "the learned priors moved a rank")
	assert.True(t, bytes.Contains(b, []byte(`"type_prior": 0.5455`)), "incident-cli must use the learned deploy prior")
}
