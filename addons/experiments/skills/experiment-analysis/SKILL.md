---
name: experiment-analysis
description: Analyze A/B experiments rigorously — check Sample Ratio Mismatch, 95% confidence intervals, guardrails, power, warehouse SQL sync, Worksuite readouts, and Draft Factory rollouts.
tags:
  - experiments
  - analytics
  - ab-testing
  - statistics
---

# Experiment Analysis & Decision Playbook

Use this playbook when analyzing controlled A/B or multivariate experiments in the `experiments.samples.railgrid.ai` add-on.

## 1. Always Check Data Quality & SRM First

Before interpreting any lift or p-value, call `get_experiment_results` and inspect:

1. **Sample Ratio Mismatch (SRM):** Check `sampleRatioMismatch`, `srmChiSquared`, and `srmPValue`.
   - If `srmPValue < 0.01` (with total exposures ≥ 100), **DO NOT recommend shipping**. Explain the expected vs observed traffic split and recommend checking SDK bucketing, bot filtering, redirect drops, or event ingestion loss first.
2. **Sample Progress & Power:** Compare `totalExposures` against `targetSampleSize` and check `observedPower` on treatment variants.
   - Use `calculate_sample_size` with the control baseline rate and metric MDE to determine how many exposures are required for 80% power at α = 0.05.
   - Warn against premature stopping ("peeking") when sample size is still far below target or the 95% CI spans zero.

## 2. Evaluate Primary & Guardrail Metrics Together

For each metric in `metricResults` (primary + guardrails):

- Report **Control Rate**, **Treatment Rate**, **Relative Lift (%)**, **95% Confidence Interval (`[ciLower%, ciUpper%]`)**, **two-sided p-value**, and **Statistical Power**.
- Respect each metric's optimization `direction` (`higher_is_better` vs `lower_is_better`). A statistically significant increase in a `lower_is_better` guardrail (such as error rate or latency) is a **regression** and blocks rollout even if the primary metric wins.
- Inspect `cumulativeTrend` to verify whether lift and p-value are stabilizing over time rather than driven by a single-day novelty spike.
- Inspect `segments` to surface heterogeneous treatment effects (e.g., strong lift on `web` but regression on `mobile`).

## 3. Platform Workflows

Call `get_integrations` to see which optional Railgrid platform add-ons are bound in this workspace:

- **Warehouse & Semantic SQL (`semantic-ai`, `data-warehouse`):** Use `sync_warehouse_metrics` to compile governed SQL from a `SemanticModel` or execute warehouse SQL against an imported `Table`. When unbound, inspect the returned `previewSQL` so the team can validate the query before connecting a warehouse.
- **Worksuite Readout (`worksuite`):** When an experiment is ready for review or conclusion, call `publish_experiment_readout` to publish a structured Statsig-style Markdown readout to Worksuite and link `spec.linkedDocumentRef`.
- **Factory Rollout / Flag Cleanup (`factory`):** After a clear ship or rollback decision, call `create_rollout_workitem` to queue a **`Draft`** WorkItem on the linked repository's Factory Pipeline (WorkItems are always created in `Draft` state so an engineer can review before activating autonomous PR generation).

## 4. Decision Rubric

- **SHIP:** No SRM (`srmPValue >= 0.01`), primary metric statistically significant in favorable direction with 95% CI excluding 0, no significant guardrail regressions, and adequate sample/duration.
- **HOLD / KEEP RUNNING:** No SRM and no guardrail regression, but primary 95% CI still crosses 0 or sample is underpowered.
- **ROLL BACK / STOP:** Statistically significant primary or guardrail regression, or unrecoverable SRM invalidating the run.
