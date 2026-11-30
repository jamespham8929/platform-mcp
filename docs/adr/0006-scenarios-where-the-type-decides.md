# 6. Scenarios where the type prior decides

Date: 2026-11-30

## Status

Accepted

## Context

incident-cli scores each candidate partly by its type. Its ADR 0008 fitted
these type priors on the gym's labeled runs. Then no gym rank moved. The
cascade pass and the service decided every rank, so the gym could not tell
one set of priors from another.

A type prior only decides a rank when two candidates match on everything
else. In the gym, a change scores `0.5^(lead/15m) * (0.60 + 0.30 * prior)`
once the walk reaches its service. Its size is always 0.6. So two changes on
the same service differ only in their type and their time. A gap between two
priors is worth a fixed lead time:

- The built-in priors give a deploy 0.90 and a config change 0.85. A deploy
  outranks a config change that is up to 23 seconds newer.
- The learned priors in `gym/priors-learned.json` give a deploy 0.5455 and a
  config change 0.8636. A config change outranks a deploy that is up to 153
  seconds newer.

## Decision

- Eight new scenarios form the group `priors`. In each one, a deploy and a
  config change hit the same service, 10 or 60 seconds apart. One of them
  sets failureRate to 0.3. The other changes nothing the service reads. No
  chaos fault runs.
- The set is balanced. A deploy is the cause in four scenarios and the
  distraction in the other four. The same goes for a config change. In each
  half, the cause comes first in two scenarios and second in two. So every
  fixed order of types gets 4 of 8 first. The set cannot say which type
  causes more incidents. It measures how much time a prior can outweigh.
- A 10 second gap is inside both margins, so the type decides under both
  sets of priors. A 60 second gap is between them. There the built-in
  priors let the newer change win. The learned priors still let the config
  change win.
- The scenarios were written and pushed in commit ffa737d, before any of
  them was recorded. The commit message holds the predicted rank under each
  set of priors. We got the predictions by replaying older recordings with a
  second change added by hand.
- incident-cli did not change while the set was scored. It stayed at
  689e0a7. The learned priors are still fitted on tuning and held-out only.
  The new runs are in `gym/labels.json`, but that fit does not read them.
- A smoke run on its own shop checked two Helm upgrades 10 seconds apart. The
  second upgrade kept the first one's failureRate, because the gym upgrades
  with `--reuse-values`.
- The nightly job now records on two runners. 31 shops need 279 pods, and
  one kind node holds 250.

## Results

Rank is where the planted cause sits in the baseline's answer, with the
graph.

| scenario | built-in, predicted | built-in | learned, predicted | learned |
|----------|---------------------|----------|--------------------|---------|
| checkout-deploy-10s-bad-config | 2 | 2 | 1 | 1 |
| checkout-config-10s-bad-deploy | 1 | 1 | 2 | 2 |
| inventory-bad-config-10s-deploy | 2 | 2 | 1 | 1 |
| inventory-bad-deploy-10s-config | 1 | 1 | 2 | 2 |
| frontend-deploy-60s-bad-config | 1 | 1 | 1 | 1 |
| frontend-config-60s-bad-deploy | 1 | 1 | 2 | 2 |
| checkout-bad-config-60s-deploy | 2 | 1 | 1 | 1 |
| checkout-bad-deploy-60s-config | 2 | 2 | 2 | 2 |

15 of 16 predictions held. The cause was always first or second.

| setup | top-1 | top-3 | MRR | top answer was a distraction |
|-------|-------|-------|-----|------------------------------|
| baseline | 0.625 | 1.000 | 0.812 | 0.375 |
| baseline, priors learned on tuning and held-out | 0.500 | 1.000 | 0.750 | 0.500 |
| baseline, no graph | 0.000 | 0.250 | 0.125 | 0.000 |
| baseline, graph missing one edge | 0.500 | 0.750 | 0.625 | 0.250 |

With the learned priors, the config change ranked first in all eight. With
the built-in priors, the deploy ranked first at 10 seconds. At 60 seconds
the newer change ranked first, with one exception.

The exception is the one miss, and the commit message named it as a risk.
In checkout-bad-config-60s-deploy, the first error anomaly on checkout sat 51
seconds after the bad config. The harmless deploy came 9 seconds after that.
The cascade pass halves a change that comes after the anomalies on its
service start. So the deploy fell to 0.364, and the cause ranked first with
both sets of priors. In the mirror scenario, checkout-bad-deploy-60s-config,
the first anomaly sat 96 seconds after the cause. The harmless change came
before it and kept its full score.

incident-cli finds anomalies on a one minute grid that ends at the page. So
an onset is only known to the minute. Across the eight scenarios, the first
anomaly on the changed service sat 46 to 116 seconds after the cause. In the
older recordings it was 90 to 116 seconds. A change 60 seconds after the
cause can land on either side of it.

The closest pair of scores was 0.6926 and 0.6860, in
inventory-bad-deploy-10s-config with the built-in priors. So no rank here
depends on rounding.

Without the graph, only the two frontend scenarios kept the cause in the top
three, because frontend is the paged service. With the graph missing the
checkout to inventory edge, both inventory scenarios missed. The walk could
not go past checkout, as in ADR 0004 and ADR 0005.

## Consequences

- The gym can now tell two sets of priors apart. Five of the eight ranks
  moved between them. Outside this group, the learned priors still move no
  rank.
- The set cannot say which priors are right, because it is balanced. It
  shows how far each set reaches. With the built-in priors, the type decides
  between changes up to 23 seconds apart. After that, the timing decides.
  With the learned priors, a config change beats a deploy on the same
  service unless the deploy is more than 153 seconds newer. That is a long
  time for a type to outweigh. It supports incident-cli's ADR 0008, which
  keeps the built-in priors as the default.
- The two scenarios with a harmless change 60 seconds after the cause sit
  on the edge of the cascade rule. A new recording can move either one. The
  nightly runs will show how often.
- These scenarios have no fault. So showing the chaos runs changes nothing
  here, and the shop's anomalies are never the cause.
- The test for the committed recordings pins the ranks with both sets of
  priors. A change to incident-cli that moves one fails CI.
- Each scenario has one recording so far.
