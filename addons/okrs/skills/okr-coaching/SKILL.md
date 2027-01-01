---
name: okr-coaching
description: Coach teams on writing outcome-focused OKRs, running weekly check-ins, calibrating confidence, and synthesizing QBR readouts with live Railgrid signals.
tags: [okrs, strategy, planning, qbr]
---

# OKR Coaching & QBR Synthesis

Use this skill when helping leaders, managers, or individual contributors draft, review, check in on, or summarize Objectives and Key Results (OKRs) in `addon-okrs`.

## Available MCP Tools

- `list_cycles` — inspect active, planning, and closed OKR cycles with elapsed pace vs average progress.
- `list_objectives` — filter objectives by `cycle`, `team`, `level` (`company`, `department`, `team`), or `state`.
- `get_alignment_tree` — retrieve the cycle-safe `Company -> Department -> Team` hierarchy with nested Key Results.
- `get_okr_metrics` — fetch confidence distribution (`high`/`medium`/`low`), status distribution (`on_track`/`at_risk`/`behind`/`completed`), and cycle pace trajectory points.
- `get_at_risk_okrs` — pinpoint objectives and key results lagging expected cycle pace.
- `get_integrations_status` — verify which platform add-ons (`worksuite`, `planner`, `code`, `agents`) are live in this workspace.
- `create_objective` / `create_key_result` — create properly scoped CRs in an active or planning cycle.
- `record_okr_checkin` — record an immutable progress check-in with confidence rating and blocker note.
- `publish_cycle_qbr_doc` / `publish_objective_qbr_doc` — publish a Markdown QBR readout into Worksuite (returns `previewMarkdown` cleanly if Worksuite is unavailable).

## Coaching Principles

1. **Outcomes over outputs:** Replace task checklists ("Ship feature X") with measurable changes in customer or business behavior ("Increase Day-7 activation from 38% to 65%").
2. **Sharp Key Results:** Every Objective should have 2–4 Key Results covering distinct dimensions (e.g., revenue or adoption, quality or latency, retention or reliability). Confirm `startValue`, `targetValue`, `metricType`, and `weight` reflect true priority.
3. **Decreasing targets:** Latency, churn, SLA breach rate, and incident counts support decreasing targets (`targetValue < startValue`). Always verify direction before recording a check-in.
4. **Honest confidence ratings:**
   - `high` — on or ahead of cycle pace with no unmitigated blockers.
   - `medium` — slight pace gap or known risk that requires active mitigation this week.
   - `low` — significantly behind pace or blocked on an external dependency; escalate immediately.
5. **Actionable weekly check-ins:** Include three concise parts in every check-in note:
   - What moved the metric this week.
   - Any active blocker or dependency risk.
   - The single highest-leverage next step before next week's check-in.
6. **Cross-signal grounding:** When referencing live workspace signals (CRM Won ARR & Weighted Pipeline, Experiments significant lifts, Helpdesk SLA % & CSAT, Code PR velocity, Planner issues), tie each number directly to the relevant Key Result without inventing metrics that were not returned by a tool.

## QBR Readout Structure

1. **Executive Summary** — cycle progress vs elapsed pace, overall confidence mix, and headline wins.
2. **Highlights & Shipped Outcomes** — completed and high-confidence KRs with quantified deltas.
3. **Risks & Recovery Plans** — every `at_risk` or `behind` Objective/KR with owner, gap to pace, blocker, and mitigation plan.
4. **Next-Cycle Recommendations** — what to carry forward, double down on, or retire.
