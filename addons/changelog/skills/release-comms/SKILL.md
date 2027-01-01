---
name: release-comms
description: Draft LaunchNotes-grade release notes from merged Code pull requests, analyze readership engagement, and publish launch announcements to Worksuite.
tags:
  - changelog
  - releases
  - product
  - comms
---

# Release Communications & Changelog Playbook

Use this playbook when drafting release notes, curating changelog feeds, analyzing adoption metrics, or publishing launch announcement documents in the `changelog.samples.railgrid.ai` add-on.

## 1. Grounding in Live Workspace Data

Always inspect live workspace state before writing release copy or recommending launch timing:

- Call `get_integrations` first to discover which optional platform add-ons (`code`, `factory`, `worksuite`, `agents`) are connected in this workspace.
- Call `list_release_notes` and `get_release_note` to match existing version cadence, product area names, tone, and tags.
- Call `get_changelog_engagement` to identify top-performing releases, reaction sentiment (`rocket`, `heart`, `celebrate`, `eyes`, `thumbsup`), and subscriber reach by product area.

## 2. Code PR to Release Note Automation

When `code.railgrid.ai` is available:

1. Call `list_workspace_prs` to inspect open and merged pull requests across connected repositories.
2. Group customer-facing changes under crisp outcome-oriented headings: **New**, **Improvements**, **Fixes**, **Security**, and **Breaking Changes**. Strip noisy internal chore/refactor commits unless they affect users.
3. Call `draft_release_from_prs` (with `dryRun: true` first if reviewing copy) to create a `draft` `ReleaseNote` referencing the selected PRs. Never auto-publish a draft without explicit user confirmation.

## 3. Publishing & Cross-App Launch Comms

- **Worksuite Launch Announcements (`worksuite.railgrid.ai`):** Call `publish_announcement_doc` to publish a structured launch announcement document (summary, highlights, engagement stats, linked PRs, and GTM checklist) directly to Worksuite. If Worksuite is unbound or permission-gated, share the returned `previewMarkdown` so the user can publish with their session, copy Markdown, or download `.md`.
- **Publishing a ReleaseNote:** Call `publish_release_note` only after title, version, summary, audience (`public`, `internal`, or `beta`), and product area are verified.
- **Tone & Structure:** Lead with user benefit, keep summaries to one scannable sentence, include concrete code/API snippets for breaking or developer changes, and highlight migration steps clearly.
