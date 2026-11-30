# platform-mcp

An MCP server with read-only tools over a Kubernetes platform, and an eval
that grades AI incident investigators on incidents with a known cause.

## The problem

AI agents that investigate incidents are everywhere in 2026. Few of them can
say how often they are right. Real incidents have no answer key, so a demo
shows the cases that worked.

This portfolio can make the answer key. chaos-operator breaks a known service
in a known way at a known time, and it records the run. incident-cli already
ranks candidate causes with a simple model. So an agent can be measured
against that model, on incidents where the right answer is known.

This repo holds phases 1 and 2 of that plan. Phase 1 is the tools, an
investigator on Claude, a baseline, and an offline eval on synthetic
incidents. Phase 2 is the incident gym. chaos-operator breaks a real service
on kind, Prometheus pages, and the gym records it. CI replays the recordings
without a cluster.

## Tools

Every tool is read only. The server registers a tool only when its backend is
configured, so an agent never sees a tool that can only fail.

| Tool | Reads | Returns |
|------|-------|---------|
| `investigate` | incident-cli, with the event sources the operator set | ranked causes with score parts, and the timeline |
| `chaos_runs` | chaos-operator run records, through kubectl | runs in a time range, with outcome and target |
| `slo_state` | k8s-slo-tracker's gated decisions, from Prometheus | severity per SLO, burn rate bounds per window, staleness |

Each item in a result has an `evidence_id`, such as
`event:dep-checkout-4821`, `chaos:payments/nightly/20261124T030005Z` or
`slo:checkout/availability`. An investigator must cite these IDs, and the eval
checks every citation against what the tools really returned.

The agent picks only the service, the time and the window. Files, repos,
clusters and URLs are fixed by whoever starts the server. A service name must
match a strict pattern, and it is passed to incident-cli as `--service=<name>`,
so it can never become a flag. Prometheus queries have a 10 second limit and a
cap of 500 series.

## Use it from Claude Code

```bash
go install github.com/jamespham8929/platform-mcp/cmd/platform-mcp@latest
```

Add it to `.mcp.json`:

```json
{
  "mcpServers": {
    "platform": {
      "command": "platform-mcp",
      "args": [
        "serve",
        "--incident-cli", "incident",
        "--github-repo", "jamespham8929/gitops-platform-demo=sample-service",
        "--chaos-from-cluster", "--kube-context", "kind-platform",
        "--prometheus-url", "http://localhost:9090",
        "--graph", "deps.json"
      ]
    }
  }
}
```

`serve` speaks MCP on stdin and stdout and logs each call on stderr.
`--now 2026-01-15T12:00:00Z` fixes the clock, which helps when you replay an
old incident.

## The investigator

`internal/agent` holds two investigators behind one interface.

- `baseline` calls `investigate` and returns incident-cli's top three causes.
  It is the number to beat.
- `claude` runs Claude Opus 5.5 in a tool loop. It lists the server's tools,
  forms a view, and finishes by calling `submit_answer` with at most three
  causes. Each cause must be an `event:` or `chaos:` ID. An SLO state is a
  symptom, so it can support a cause but cannot be one. "Not enough evidence"
  is a valid answer. The agent suggests a next step and never takes one.

The loop runs on the Messages API in this repo, so the eval controls and
records every tool call. The system prompt and tool list never change between
runs, and both are cached. Each investigation has a turn limit (12) and a cost
limit ($1.00). A whole eval run has its own limit ($5 by default). A refusal
falls back to another model inside the same call, and each result records
which model served each turn.

## Eval

```bash
go run ./cmd/platform-mcp eval --incident-cli incident                  # baseline
go run ./cmd/platform-mcp eval --incident-cli incident --no-graph       # baseline without the graph
ANTHROPIC_API_KEY=... go run ./cmd/platform-mcp eval --investigator claude --limit 20 --out results/claude.json
```

The scenarios in `testdata/synthetic` come from incident-cli's benchmark
(seed 7, 100 incidents, 12 noise events each, 35% upstream causes). The
export gives every event a random ID and a title drawn the same way for the
cause and the noise, and it shuffles the order. So nothing in an event says
which one is the answer. The grader reads the answer from a truth block the
investigator never sees.

Scorecard from CI:

| setup | top-1 | top-3 | MRR | upstream top-1 | citations ok | cost per incident |
|-------|-------|-------|-----|----------------|--------------|-------------------|
| baseline | 0.810 | 0.990 | 0.892 | 0.750 | 1.000 | $0 |
| baseline, no graph | 0.790 | 0.980 | 0.878 | 0.458 | 1.000 | $0 |
| claude-opus-5-5 | not run yet | | | | | |

The Claude row is empty because no API key was available when this was
built. The `Agent eval` workflow runs it by hand with the
`ANTHROPIC_API_KEY` secret, and it stops at a cost limit you set.

Two checks keep these numbers honest.

- The baseline goes through MCP and the real incident-cli binary. It must rank
  every planted cause exactly where the benchmark ranked it, in all 100
  scenarios, with and without the graph. It does. So the server loses nothing
  on the way.
- CI re-exports the scenarios from incident-cli and fails if they differ from
  the committed ones.

Read the synthetic results with care. The benchmark plants causes with the
same assumptions the correlator scores with: recent changes, deploys and
config changes, upstream services. On this data the correlator is close to
the best possible ranking. An agent will have a hard time beating it here,
and that is fine. Phase 2 moves to real incidents on kind, where the signals
are messier. See [ADR 0002](docs/adr/0002-grading-investigators.md).

## The incident gym

The synthetic incidents favor the correlator, because they were planted with
the same assumptions it scores with. The gym uses real faults instead. It
runs on kind, records what happened, and replays it later without the
cluster. See [ADR 0003](docs/adr/0003-incident-gym.md).

Every scenario gets its own copy of this shop, built from four copies of
gitops-platform-demo's sample service:

```
loadgen -> frontend -> checkout -> inventory
loadgen -> recommendations
```

chaos-operator injects the fault. The gym also makes the changes a real
incident has around it, and Prometheus pages on frontend.

The first five scenarios are the tuning set. They shaped incident-cli's
cascade rules. The next ten are the first held-out set, and the eight after
them are the second. Each held-out set was written and pushed, with
predictions, before it was recorded or replayed. The last eight test the type
priors, and they were pushed with predictions too.

| scenario | group | fault | distraction |
|----------|-------|-------|-------------|
| inventory-latency | tuning | 400ms latency on inventory | recommendations deploys 3 minutes before |
| inventory-latency-deploy-after | tuning | 400ms latency on inventory | checkout deploys 1 minute after the latency starts |
| checkout-pod-kill | tuning | checkout pods killed every minute | a frontend flag turns on 2 minutes before |
| inventory-pod-kill-frontend-deploy | tuning | inventory pods killed every minute | frontend deploys 4 minutes before |
| checkout-bad-deploy | tuning | a checkout deploy fails 30% of orders | an inventory flag turns on 1 minute before |
| frontend-latency | held-out | 400ms latency on frontend, the paged service | checkout deploys 3 minutes before |
| checkout-latency | held-out | 400ms latency on checkout | recommendations deploys 2 minutes before |
| checkout-latency-inventory-deploy | held-out | 400ms latency on checkout | inventory deploys 4 minutes before |
| inventory-latency-inventory-flag | held-out | 400ms latency on inventory | an inventory flag turns on 1 minute before |
| inventory-latency-frontend-deploy-after | held-out | 400ms latency on inventory | frontend deploys 1 minute after the latency starts |
| inventory-bad-deploy | held-out | an inventory deploy fails 30% of orders | a frontend flag turns on 2 minutes before |
| frontend-bad-deploy | held-out | a frontend deploy fails 30% of orders | inventory deploys 3 minutes before |
| checkout-timeout-config | held-out | a config change sets checkout's upstream timeout to 100us | an inventory flag turns on 2 minutes before |
| checkout-pod-kill-inventory-deploy-after | held-out | checkout pods killed every minute | inventory deploys after the kills start |
| inventory-pod-kill-checkout-flag | held-out | inventory pods killed every minute | a checkout flag turns on 1 minute before |
| checkout-latency-200ms-inventory-deploy | held-out-2 | 200ms latency on checkout | inventory deploys 3 minutes before |
| checkout-latency-checkout-flag | held-out-2 | 400ms latency on checkout | a checkout flag turns on 1 minute before |
| checkout-latency-jitter | held-out-2 | 300ms latency on checkout, with 150ms of jitter | recommendations deploys 2 minutes before |
| inventory-latency-jitter-checkout-deploy | held-out-2 | 400ms latency on inventory, with 200ms of jitter | checkout deploys 3 minutes before |
| inventory-latency-600ms-checkout-flag | held-out-2 | 600ms latency on inventory | a checkout flag turns on 1 minute before |
| checkout-pod-kill-inventory-flag | held-out-2 | checkout pods killed every minute | an inventory flag turns on 1 minute before |
| inventory-pod-kill-checkout-deploy | held-out-2 | inventory pods killed every minute | checkout deploys 2 minutes before |
| checkout-latency-inventory-deploy-after | held-out-2 | 400ms latency on checkout | inventory deploys 1 minute after the latency starts |
| checkout-deploy-10s-bad-config | priors | a checkout config change fails 30% of orders | checkout deploys 10 seconds before |
| checkout-config-10s-bad-deploy | priors | a checkout deploy fails 30% of orders | a checkout config change 10 seconds before |
| inventory-bad-config-10s-deploy | priors | an inventory config change fails 30% of orders | inventory deploys 10 seconds after |
| inventory-bad-deploy-10s-config | priors | an inventory deploy fails 30% of orders | an inventory config change 10 seconds after |
| frontend-deploy-60s-bad-config | priors | a frontend config change fails 30% of orders | frontend deploys 1 minute before |
| frontend-config-60s-bad-deploy | priors | a frontend deploy fails 30% of orders | a frontend config change 1 minute before |
| checkout-bad-config-60s-deploy | priors | a checkout config change fails 30% of orders | checkout deploys 1 minute after |
| checkout-bad-deploy-60s-config | priors | a checkout deploy fails 30% of orders | a checkout config change 1 minute after |

In the bad deploy and config scenarios, the change is the cause. They catch
an investigator that learned to never blame a change.

In the priors set, two changes hit the same service close together, and only
one breaks it. Service and size cannot tell them apart, so the type prior
and the timing decide. The set is balanced. Each type is the cause in four
scenarios and the distraction in the other four. So no fixed order of types
can score more than half. What the set measures is how much time a type
prior can outweigh.

```bash
gym/up.sh        # kind, the stack, chaos-operator and one shop per scenario
# let the shops warm up for about 95 minutes
kubectl --context kind-gym -n monitoring port-forward svc/kube-prometheus-stack-prometheus 19090:9090 &
go run ./cmd/platform-mcp gym record
go run ./cmd/platform-mcp gym replay --incident-cli incident   # needs prometheus and promtool
```

A recording holds the shop's raw metric samples, the changes as incident-cli
events, and chaos-operator's run records. A replay loads the samples into a
fresh Prometheus with promtool. Then the real incident-cli and the real tools
run on top, with the clock set to the page. So any query an investigator
makes gets a real answer, and a replay takes about a second.

The investigator never sees the chaos runs, because they are the answer key.
A cause is right when it names the faulted service through a metric anomaly,
or cites the change that caused it. A symptom on frontend does not count, and
neither does a distraction.

Scorecard from replaying the committed recordings, with incident-cli from
main. The tuning set shaped incident-cli's cascade pass. The first held-out
set judged that pass, and then it shaped the hop check below. The second
held-out set judges the rules as they are now. The priors set makes the type
of change decide.

| setup | tuning top-1 | held-out top-1 | held-out-2 top-1 | held-out-2 top-3 | held-out-2 MRR | top answer was a distraction | priors top-1 | citations ok |
|-------|--------------|----------------|------------------|------------------|----------------|------------------------------|--------------|--------------|
| baseline | 1.000 | 0.700 | 0.875 | 1.000 | 0.938 | 0.125 | 0.625 | 1.000 |
| baseline, no graph | 0.000 | 0.100 | 0.000 | 0.375 | 0.125 | 0.000 | 0.000 | 1.000 |
| baseline, graph missing one edge | 0.400 | 0.500 | 0.500 | 1.000 | 0.729 | 0.500 | 0.500 | 1.000 |
| baseline, priors learned on tuning and held-out | 1.000 | 0.700 | 0.875 | 1.000 | 0.938 | 0.125 | 0.500 | 1.000 |
| claude-opus-5-5 | not run yet | | | | | | | |

The distraction column counts held-out-2 scenarios only. The missing-edge
graph leaves out checkout to inventory, to see what a wrong graph costs.

### What the gym found

The first replay scored 0 of 5, even in the top three. On the synthetic
incidents the same ranking scored 0.810 top-1. Here is where incident-cli
ranked the first right answer, before and after the fix:

| scenario | before | after |
|----------|--------|-------|
| inventory-latency | 6 of 9 | 1 |
| inventory-latency-deploy-after | 7 of 9 | 1 |
| checkout-pod-kill | 5 of 10 | 1 |
| inventory-pod-kill-frontend-deploy | 10 of 14 | 1 |
| checkout-bad-deploy | 4 of 6 | 1 |

Three things went wrong, and they added up.

- The page's own symptoms ranked first. frontend's error ratio is an anomaly
  on the paged service, so it got a full service score. incident-cli's docs
  say not to watch the SLI that paged. But one query file watches every
  service, and any of them can page, so the paged SLI is always in it.
- A fault spreads up the call chain within one minute. Every anomaly then has
  the same onset, so timing could not tell the cause from its symptoms.
- The graph made it worse. It scored a service lower for each hop from the
  page, and a cascade starts at the furthest service that broke.

incident-cli now traces the cascade
([its ADR 0006](https://github.com/jamespham8929/incident-cli/blob/main/docs/adr/0006-symptoms-and-cascades.md)).
It walks from the paged service through dependencies that broke no later than
their caller. The broken service whose own dependencies are fine is where the
failure starts, and its events get full relevance. A symptom that a broken
dependency explains is scaled down, and the tool output says why.

Those five incidents shaped the rules, so 5 of 5 only shows the fix works on
what the gym found. Without the graph nothing changed, because the rules need
edges to follow. The synthetic benchmark has no metric anomalies, so its
numbers did not move.

### The held-out test

The ten held-out scenarios were written and pushed with a prediction for each
before any of them was recorded (commit a4ef43b). With the graph, the
baseline named the cause first in 5 of 10, and every prediction held.
[ADR 0004](docs/adr/0004-held-out-results.md) has every scenario.

- Four misses come from where a call is measured. The caller measures each
  call's latency and errors, and the queries file them under the service
  being called. So a delay or a short timeout at checkout makes inventory
  look broken too, and the walk goes one service too deep. A change on that
  service then ranks first.
- One miss is a harmless inventory flag one minute before the fault. The rule
  that ranks a change above the anomaly it explains put the flag first.
- A graph without the checkout to inventory edge also got 5 of 10, but a
  different five. Its misses are one service too shallow.

### Comparing both sides of a hop

The mean latency of each hop showed where the delay came from. With the
fault on checkout, frontend waited 0.94s longer on checkout, but checkout's
own handlers were only 0.51s slower. checkout also waited 0.51s longer on
inventory, and inventory's handlers did not slow down at all. So checkout
added delay on both sides of itself. With the fault on inventory, checkout's
handlers were as slow as frontend saw them, so the delay passed through.

incident-cli now compares the two sides
([its ADR 0007](https://github.com/jamespham8929/incident-cli/blob/main/docs/adr/0007-where-a-shift-is-added.md)).
`gym/anomaly-queries.json` marks each query that callers measure with
`caller_view_of`. Its latency queries are means, because the p99 from the
service's buckets reads about 0.995s for both 0.51s and 0.94s.

With the hop check, the first held-out set goes from 5 of 10 to 7 of 10, and
the tuning set stays at 5 of 5. Both checkout-latency scenarios now pass.
frontend-latency and checkout-timeout-config still miss. In both, only one
hop breaks, and these metrics cannot say which end of it is at fault.

### The second held-out test

The first held-out set shaped the hop check, so eight new scenarios judge it.
They were written and pushed with a prediction for each before any of them
was recorded (commit 3ffb7e1). incident-cli did not change while they were
scored. The baseline named the cause first in 7 of 8, and every prediction
held. [ADR 0005](docs/adr/0005-second-held-out-set.md) has every scenario.

- The hop check had room to spare. With the fault on checkout, checkout's
  handlers saw about half of the delay frontend saw. With the fault on
  inventory, they saw all of it. The check's line is at three quarters. A
  weaker delay and jitter on either service did not move that.
- The one miss is a harmless checkout flag one minute before a delay on
  checkout. The rule that ranks a change above the anomaly it explains put
  the flag first, and the cause second. The prediction said so.
- 600ms on inventory also broke its health probes, which time out after 1s.
  kubelet restarted the containers, and every order failed. The walk still
  went to inventory, but the scenario tested the error path more than the
  hop check.

All 23 recordings have now shaped or judged the rules. The next change to
incident-cli needs a third held-out set.

### Learning the type priors

incident-cli scores each candidate partly by its type, with hand-set priors.
Every gym run has a known cause, so the gym can label every candidate.

```bash
go run ./cmd/platform-mcp gym replay --incident-cli incident --labels gym/labels.json
incident priors fit --labels gym/labels.json --groups tuning,held-out --out gym/priors-learned.json
go run ./cmd/platform-mcp gym replay --incident-cli incident --priors gym/priors-learned.json
```

A candidate is a cause when citing it would count as right. We fitted on
tuning and held-out, and pushed the file with predictions before any replay
used it (commit 2ced058). Held-out-2 tests it.

The fit lowered deploys from 0.90 to 0.545, and flags from 0.80 to 0.50.
Most gym deploys and every gym flag are distractions we planted, so the fit
learned our mix. No rank moved in tuning or either held-out set. The cascade
pass decides those ranks. The priors
lowered every score, but no gap closed enough to swap two candidates. On
incident-cli's synthetic
benchmark, where most causes are deploys, the learned priors did worse.
incident-cli keeps its built-in priors as the default
([its ADR 0008](https://github.com/jamespham8929/incident-cli/blob/main/docs/adr/0008-learning-the-type-priors.md)).

### Testing the type priors

To test priors at all, the gym needs scenarios where the type decides the
rank. So the priors set puts a deploy and a config change on the same
service, 10 or 60 seconds apart. Only one of them breaks it. The scenarios
were pushed with a predicted rank under each set of priors before any was
recorded (commit ffa737d). 15 of 16 predictions held.
[ADR 0006](docs/adr/0006-scenarios-where-the-type-decides.md) has every
scenario.

- A gap between two priors is worth a fixed lead time. With the built-in
  priors, a deploy outranks a config change up to 23 seconds newer. With
  the learned ones, a config change outranks a deploy up to 153 seconds
  newer.
- So at 10 seconds the type decides under both. The built-in priors put the
  deploy first, and the learned ones put the config change first. At 60
  seconds the built-in priors let the newer change win. The learned ones
  still put the config change first.
- Five of the eight ranks moved between the two sets of priors. The set is
  balanced, so this does not say which set is right. It shows the learned
  priors outweigh more than two minutes of timing.
- The one miss was named as a risk before recording. The errors on checkout
  started before a harmless deploy 60 seconds after the cause. The cascade
  pass halved that deploy, so the cause ranked first with both sets of
  priors.

The tests for the committed recordings pin every scenario's rank, with the
built-in priors and with the learned ones. A change to incident-cli that
moves one fails CI until the scorecard moves with it. They also check that
`gym/labels.json` and `gym/priors-learned.json` match what the recordings
give.

## Layout

```
cmd/platform-mcp/       serve, eval, and gym record and replay
internal/tools/         the MCP tools and their evidence IDs
internal/incidentcli/   runs incident-cli and reads its v1 JSON
internal/chaos/         reads chaos-operator run records
internal/slo/           reads k8s-slo-tracker decisions from Prometheus
internal/promapi/       instant queries with a time limit and a series cap
internal/agent/         the Claude investigator, the baseline, citations, cost
internal/eval/          scenarios, grading, the scorecard
internal/gym/           records gym scenarios on kind, replays and grades them
gym/                    the shop, the scenarios, the recordings, and up.sh
testdata/               fixtures written by the other repos' own code
docs/adr/               why the server looks like this, and how grading works
```

## Tests

```bash
go test ./...
INCIDENT_CLI=$(which incident) go test ./...   # adds the contract tests and gym replays
```

The gym replay tests also need `prometheus` and `promtool` on the PATH. CI
pins Prometheus 3.14.0. The recorder's tests run against a fake cluster, a
fake clock and a fake Prometheus that answers like the real one. A smoke run
on kind found the one thing they missed: `/api/v1/alerts` refuses a POST.

Every tool test goes through a real MCP client session. One test builds the
binary and talks to `serve` over stdio, the way Claude Code would. The agent
tests point the real Anthropic SDK at a fake Messages endpoint, so a request
or response shape the SDK does not accept fails the test. They also check the
fields that matter: caching, effort, fallbacks, the strict answer tool, and
thinking blocks sent back unchanged.

The fixtures come from the other repos' code, not from copies of it.

- `chaos-experiments.json` was written by chaos-operator's `history` module.
- `slo-tracker-series.json` was written by k8s-slo-tracker's
  `DecisionExporter`, through [scripts/slo-fixture.py](scripts/slo-fixture.py).
- `investigate-v1.json` is incident-cli's own golden file.

## Limitations

- The synthetic scenarios only exercise `investigate`.
- The gym has 23 incidents with one recording each. That is enough to read
  one by one, but thin for a rate. The nightly runs show how much a rank
  moves between recordings.
- The shop has one caller for each service. So when only one hop breaks, the
  gym cannot say which end of it is at fault.
- In the gym, the evidence for a chaos fault is a metric anomaly. The
  investigator gets no Kubernetes events or logs yet, and `slo_state` is not
  used, because k8s-slo-tracker's daemon is not in the gym yet.
- Cost is estimated from list prices in `internal/agent/pricing.go`. It is
  for comparing runs, not a bill.
- `slo_state` reads the `service` label only. The ServiceMonitor renames the
  daemon's `namespace` label, so the tool does not use it.

## License

MIT
