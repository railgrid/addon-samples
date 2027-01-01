---
name: onboarding-ops
description: Manage employee, customer, contractor, and partner onboarding journeys, overdue tasks, Worksuite 30-60-90 welcome packets, and explicit dev sandbox provisioning.
tags: [onboarding, people-ops, customer-launch]
---

# Onboarding Operations Skill

Use this skill when helping People Ops, Engineering Managers, IT, or Customer Success run onboarding playbooks and journeys in Railgrid.

## Available Capabilities

1. **Inspect Playbooks & Cohorts:**
   - Call `list_onboarding_plans` to see reusable templates (`employee`, `customer`, `contractor`, `partner`).
   - Call `list_onboarding_journeys` for active journeys, completion %, health scores (`on_track`, `at_risk`, `blocked`), and overdue counts.
   - Call `get_overdue_tasks` to surface tasks requiring immediate follow-up.

2. **Manage Journey Checklists:**
   - Call `get_journey_detail` to inspect the 5-phase timeline (`pre_start` -> `day_1` -> `week_1` -> `day_30` -> `day_90`).
   - Call `update_onboarding_task` to transition tasks (`pending`, `in_progress`, `completed`, `skipped`). Never skip a `required` task without an explicit `overrideReason` approved by the user.
   - Call `reassign_onboarding_task` to change assignee email or shift due dates (`YYYY-MM-DD`).

3. **Generate Welcome Packets / 30-60-90 Day Plans (Worksuite):**
   - Call `generate_welcome_doc` for a journey to create a personalized Markdown Document in Worksuite containing milestone dates, contacts, health score, and the full phased checklist.
   - If Worksuite is not bound in the workspace, present the returned `previewMarkdown` cleanly to the user instead of failing.

4. **Provision Dev Sandboxes (Infrastructure):**
   - **Never** provision an Infrastructure sandbox automatically on journey creation.
   - Only call `provision_sandbox` when the user explicitly requests provisioning and specifies (or confirms) the `template` name.

## Health Scoring Rules

- **Blocked:** Journey is `paused`/`cancelled`, has `>= 2` overdue tasks, or has any overdue `required` task.
- **At Risk:** Journey has `1` overdue task, or `>= 3` tasks due within 7 days while below 50% progress.
- **On Track:** All other active or planned journeys.
