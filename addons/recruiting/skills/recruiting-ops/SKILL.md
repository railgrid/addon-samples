---
name: recruiting-ops
description: Manage hiring requisitions, candidate pipelines, structured interview scorecards, Worksuite interview packets, Scheduler interviews, and employee onboarding handoffs.
tags: [recruiting, hiring, ats, interviews]
---

# Recruiting Operations Skill

Use this skill when helping Hiring Managers, Recruiters, Interviewers, or People Ops run hiring pipelines and debriefs in Railgrid.

## Available Capabilities

1. **Inspect Requisitions, Pipeline & Funnel Analytics:**
   - Call `list_job_openings` to inspect open roles, headcount attainment, days open, and stage counts.
   - Call `list_candidates` to filter applicants by job, stage, source, or keyword.
   - Call `get_pipeline_funnel` to surface stage conversion rates (exact basis points) and time-in-stage bottlenecks.
   - Call `get_integrations` to check whether Worksuite, Code, and Agents are bound in this workspace.

2. **Review Candidates & Structured Scorecards:**
   - Call `get_candidate_detail` to retrieve a candidate's profile, rubric criterion averages, recommendation breakdown, hiring consensus verdict, and submitted interview scorecards.
   - Call `search_scorecards` to query feedback across candidates, reviewers, or recommendation levels.
   - Call `submit_interview_scorecard` to capture a 1–4 structured evaluation. Duplicate scorecards from the same reviewer at the same stage are rejected under advisory lock.

3. **Advance Stages Safely:**
   - Call `advance_candidate_stage` to transition a candidate through `applied` -> `screen` -> `interview` -> `onsite` -> `offer` -> `hired` (or `rejected` / `withdrawn`).
   - Moving out of a terminal stage (`hired`, `rejected`, `withdrawn`) requires `reopen: true`.
   - Hiring beyond the job opening's `headcount` requires an explicit `overrideReason` approved by the user.

4. **Publish Interview Packets & Offer Briefs (Worksuite):**
   - Call `publish_interview_packet` to create a structured Markdown Interview Packet / Offer Brief `Document` in Worksuite containing candidate profile, consensus verdict, rubric averages, and every reviewer scorecard.
   - If Worksuite is not bound or accessible in the workspace, present the returned `previewMarkdown` cleanly to the user so they can publish with their session, copy, or download it.

## Hiring Consensus Rules

- **Strong Hire:** Average score `>= 3.50 / 4.00` with zero `no` / `strong_no` recommendations and at least 1 `strong_yes`.
- **Hire:** Average score `>= 3.00 / 4.00` and positive recommendations outnumber negative ones.
- **No Hire:** Average score `< 2.50 / 4.00` or majority `no` / `strong_no` recommendations.
- **Mixed:** Conflicting feedback or average score between `2.50` and `2.99` — recommend a focused debrief.
- **Pending:** Zero scorecards submitted yet.
