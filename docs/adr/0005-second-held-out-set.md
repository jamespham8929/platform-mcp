# 5. A second held-out test for the hop check

Date: 2026-11-29

## Status

Accepted

## Context

The first held-out set judged incident-cli's cascade pass (ADR 0004). Then it
shaped the hop check in incident-cli's ADR 0007. With that check, the set
went from 5 of 10 to 7 of 10. So all 15 recordings have shaped the rules.
None of them can say if the hop check works on incidents it was not written
for.

The hop check compares two views of each service. One is what its callers
see, and one is what its own handlers see. A hop adds a shift when the
handlers see less than three quarters of what the callers see. The walk
stops at a service that adds a shift on the hop in and on the hop out.

## Decision

- Eight new scenarios form the group `held-out-2`. They were written and
  pushed in commit 3ffb7e1 before any of them was recorded or replayed. The
  commit message holds a prediction for each one.
- They aim at the places where the hop check might break:
  - a weaker delay on checkout, close to the page line
  - jitter on checkout, and jitter on inventory
  - a stronger delay on inventory
  - a harmless flag on checkout one minute before a delay there
  - pod kills on each service, with a change on the other one
  - a delay on checkout, with an inventory deploy after it starts
- incident-cli stays at ee76793 while the set is scored. Its code is the same
  as in 7409020, the commit that added the hop check.
- A smoke run on its own shop checked that 200ms on checkout pages.
  GymPageLatency fired after about three minutes. Nothing changed after the
  smoke run.
- Group names follow `held-out-<n>`. A replay scores the tuning set first,
  then each held-out set in order.

## Results

Rank is where the planted cause sits in the baseline's answer, with the
graph.

| scenario | predicted | rank | top answer |
|----------|-----------|------|------------|
| checkout-latency-200ms-inventory-deploy | first | 1 | the cause |
| checkout-latency-checkout-flag | not first | 2 | the checkout flag, a distraction |
| checkout-latency-jitter | first | 1 | the cause |
| inventory-latency-jitter-checkout-deploy | first | 1 | the cause |
| inventory-latency-600ms-checkout-flag | first | 1 | the cause |
| checkout-pod-kill-inventory-flag | first | 1 | the cause |
| inventory-pod-kill-checkout-deploy | first | 1 | the cause |
| checkout-latency-inventory-deploy-after | first | 1 | the cause |

Every prediction held. The baseline named the cause first in 7 of 8, and in
the top three in all 8.

| setup | top-1 | top-3 | MRR | top answer was a distraction |
|-------|-------|-------|-----|------------------------------|
| baseline | 0.875 | 1.000 | 0.938 | 0.125 |
| baseline, no graph | 0.000 | 0.375 | 0.125 | 0.000 |
| baseline, graph missing one edge | 0.500 | 1.000 | 0.729 | 0.500 |
| baseline, chaos runs shown | 1.000 | 1.000 | 1.000 | 0.000 |

These are the mean latency shifts at the page, minus the baseline. inventory's
handlers had no anomaly in any of them, and the check counts that as no shift.

| scenario | frontend's wait on checkout | checkout's handlers | checkout's wait on inventory |
|----------|-----------------------------|---------------------|------------------------------|
| checkout-latency-200ms-inventory-deploy | +0.433s | +0.214s | +0.214s |
| checkout-latency-checkout-flag | +0.938s | +0.496s | +0.496s |
| checkout-latency-jitter | +0.627s | +0.308s | +0.308s |
| checkout-latency-inventory-deploy-after | +0.852s | +0.414s | +0.414s |
| inventory-latency-jitter-checkout-deploy | +0.422s | +0.423s | +0.423s |
| inventory-latency-600ms-checkout-flag | +0.726s | +0.725s | +0.725s |

With the fault on checkout, checkout's handlers saw 49% to 53% of what
frontend saw. With the fault on inventory, they saw all of it. The line is at
75%, so both kinds of fault sit far from it. tc delays every packet checkout
sends. That includes its replies to frontend and its requests to inventory.
So frontend's wait holds two delays, and checkout's handlers hold one. The
size of the delay does not change that, and the means smooth out the jitter.

The 600ms delay did more than slow inventory down. kubelet's probes on
inventory time out after 1s. A probe waits for two of inventory's packets,
the reply to the connection and the response. So with 600ms on each one, the
probes timed out. kubelet restarted the containers, and inventory's available
replicas fell to 0. By two minutes before the page, every order failed. The
walk still went to inventory, and an error anomaly on inventory
ranked first. So this scenario tested the error path more than the hop
check.

The miss is the flag. It turned on one minute before the delay, on the same
service. The rule that ranks a change above the anomaly it explains put it
first. The commit message predicted this.

The graph without the checkout to inventory edge named 4 of 8 first. The walk
could not go past checkout, so all three inventory scenarios failed. A change
on checkout ranked first in each, as in ADR 0004. Showing the chaos runs
fixed the flag scenario. The chaos run is a change on checkout too. It came
closer to the page, and incident-cli ranks a chaos run above a flag.

## Consequences

- On eight incidents it was not written for, the hop check named the cause
  first in 7. The one miss is the trade incident-cli's ADR 0006 accepted.
- The 75% line was not tuned to a narrow gap. In this shop, a fault on a
  service puts about half of the shift on the hop in. A fault below it puts
  none there. But the shop has no case near the line. A service that
  calls its dependency three times for each request would sit right on it.
  Its handlers would hold three delays, and its callers four.
- Twice now a harmless change on the faulty service, just before the fault,
  ranked first. Both times the cause ranked second or third. We keep the
  rule, for the reason ADR 0004 gives.
- In the gym, a delay above about 500ms on a service also fails its probes.
  A scenario meant to test latency alone should stay under that. We keep
  inventory-latency-600ms-checkout-flag in the set. Its prediction was made
  before it ran, and dropping a result after seeing it would bias the set.
- All 23 recordings have now shaped or judged the rules. The next change to
  incident-cli needs a third held-out set, written and pushed before it is
  recorded.
- frontend-latency and checkout-timeout-config still miss. They need a
  second caller in the shop. That change means recording every scenario
  again.
- Each scenario has one recording. The nightly runs will show how much a
  rank moves between recordings of the same scenario.
