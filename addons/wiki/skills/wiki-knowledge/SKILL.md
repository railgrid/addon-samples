---
name: wiki-knowledge
description: Search, author, revise, publish, and export workspace Wiki documentation, correlate operational runbooks, and inspect connected Railgrid platform apps.
tags: [wiki, docs, knowledge, handbook]
---

# Wiki Knowledge & Documentation Ops

Use this skill when searching team knowledge, drafting or updating documentation pages, reviewing immutable PostgreSQL revision history, correlating operational runbooks, or exporting wiki pages to Worksuite Documents in `addon-wiki` (`wiki.samples.railgrid.ai/v1alpha1`).

## Standard Operating Workflow

1. **Inspect workspace integrations first**
   - Call `get_integrations` to discover which optional Railgrid platform add-ons are bound in this workspace (`worksuite`, `code`, `planner`, `agents`).
   - Call `list_spaces` to understand the workspace knowledge taxonomy before creating or reorganizing pages.

2. **Search before creating**
   - Always call `search_wiki` (PostgreSQL full-text `tsvector` search) before authoring a new page so existing handbook docs, architecture decisions, and guides are updated instead of duplicated.
   - Call `get_wiki_page` to read the full Markdown body, outgoing `[[wiki-links]]`, reading time, and revision stats.

3. **Author and revise immutably**
   - Create new pages with `create_wiki_page` using a clean DNS-label slug, `spaceRef`, concise `summary`, and structured Markdown with `[[page-name]]` cross-links.
   - Update existing pages with `save_wiki_revision` and include a clear `changeNote`. Every edit appends a new immutable version — history is never overwritten.
   - Review prior versions with `get_page_revisions`.
   - Promote reviewed drafts with `publish_wiki_page`.

4. **Export to Worksuite**
   - Call `export_page_to_worksuite` to publish a wiki page's Markdown directly into Worksuite's virtual `documentlibraries/default` library (or a specified library).
   - If Worksuite is unavailable or lacks permission for the add-on identity, surface the returned `previewMarkdown` and `reason` so the user can publish with their browser session, copy Markdown, or download `.md`.
