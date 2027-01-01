---
name: feedback-triage
description: Triage product feedback requests using ARR-weighted priority scores, live CRM account tiers, linked experiments and pull requests, Worksuite PRDs, and Draft-only Factory WorkItems.
tags:
  - feedback
  - product
  - roadmap
---

# Feedback Triage & Roadmap Prioritization Playbook

Use this playbook when triaging customer feedback, planning roadmap quarters, drafting PRDs, or handing off approved requests to engineering in the `feedback.samples.railgrid.ai` add-on.

## 1. Prioritization & ARR Weighting

Always call `list_feature_requests` or `get_request_detail` to inspect real vote and revenue metrics before making roadmap recommendations:

- **Priority Formula:** `votes * 10 + sqrt(impactARRCents / 100000) * 5`.
  - Breadth (`votes * 10`) prevents a single whale account from drowning out widespread customer pain.
  - Square-root ARR dampening (`sqrt(ARR/$1k) * 5`) ensures enterprise revenue moves the needle without distorting rank order linearly.
- **Deduplication:** Votes are deduplicated per `(workspace, request_uid, voter_id)`. Repeated votes update ARR in place rather than inflating counts.
- **Signal Cross-Check:** Review threaded comments (especially `isOfficial: true` team updates), requester metadata, tags, and target quarters. Identify duplicate requests that should be consolidated before committing roadmap capacity.

## 2. Connected Railgrid Workflows

Call `get_integrations` first to confirm which optional platform add-ons are bound in this workspace:

- **Worksuite (`worksuite.railgrid.ai`):** Call `create_prd_doc` to publish a structured Product Requirements Document (problem statement, ARR business case, voter breakdown, acceptance criteria, and stakeholder comments) into Worksuite. If Worksuite is unbound or permission-gated, share the returned `previewMarkdown` so the user can copy, download, or publish with their session.
- **Factory (`factory.providers.railgrid.ai`):** Call `promote_to_factory` to hand off an approved request to a Factory Pipeline. WorkItems are **always created in `state: "Draft"`** (never `"Active"`) so an engineer reviews scope and acceptance criteria before autonomous PR generation begins. If the cluster CRD rejects `Draft` (`schemaLag: true`), provide the returned copyable Draft manifest.
- **Planner (`planner.providers.railgrid.ai`) & Code (`code.railgrid.ai`):** Cross-reference existing issues and pull requests to avoid duplicate work and keep roadmap status accurate (`under-review` -> `planned` -> `in-progress` -> `shipped`).

## 3. Roadmap Hygiene & Status Transitions

- Move requests cleanly with `transition_request` when scope or quarter changes.
- Pair `shipped` transitions with a `ChangelogEntry` referencing the shipped request name and an official closing comment (`isOfficial: true`).
- Summarize recommendations with concrete evidence: priority score, unique vote count, ARR impact, top requesting accounts, and recommended next action (`Plan`, `Generate PRD`, `Promote to Factory Draft`, or `Defer`).
