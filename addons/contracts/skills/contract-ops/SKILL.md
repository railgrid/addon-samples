---
name: contract-ops
description: Manage commercial contracts, SHA-256 tamper-evident signature chains, renewal ACV-at-risk calendars, CRM/Invoicing correlation, and Worksuite redline summaries.
tags: [contracts, legal, renewals, clm]
---

# Contract Operations & Legal Deal-Desk Workflow

Use this skill when managing commercial agreements, auditing SHA-256 signature chains, analyzing upcoming renewal risk and ACV-at-risk schedules, correlating contracts with CRM accounts/deals or Invoicing AR, or publishing executive redline summaries to Worksuite in `addon-contracts` (`contracts.samples.railgrid.ai/v1alpha1`).

## Standard Operating Workflow

1. **Discover live workspace integrations & portfolio state**
   - Call `get_integrations` first to check which optional Railgrid platform add-ons are bound (`worksuite`, `code`, `agents`) and what document libraries or legal/policy repositories are available.
   - Call `list_agreements` (optionally filtering by `state`, `category`, or `counterparty`) to review active, pending-signature, draft, and expiring contracts.

2. **Inspect agreements, clauses & SHA-256 signature integrity**
   - Call `get_agreement` to inspect full contract metadata, signatory roster, Markdown clauses, PostgreSQL signature chain, and immutable audit events.
   - Call `verify_signature_chain` whenever validating execution integrity or investigating tampering; every signature links `prevHash -> entryHash` anchored at `GENESIS` and records a `chain_verified` audit event.

3. **Execute contract lifecycle transitions safely**
   - Use `create_agreement` to create a new draft agreement with canonical `documentSHA256` hashing.
   - Use `send_agreement` to freeze the canonical document SHA-256 digest and move a `draft` agreement into `sent`.
   - Use `sign_agreement` only for authorized signatories explicitly listed in `spec.signers` when the agreement is `sent` or `partially_signed`.

4. **Monitor renewals & ACV at risk**
   - Call `get_upcoming_renewals` (configurable `withinDays`, default `90`) to surface expired, urgent (`<= 30d`), and upcoming (`<= 90d`) contracts sorted by days until expiry, along with `acvAtRiskCents` and the 6-month `renewalCalendar` buckets.
   - Highlight auto-renew notice deadlines (`renewalNoticeDays`) before opt-out windows close so Deal-Desk and Account Management can engage early.

5. **Publish Redline & Executive Contract Summaries to Worksuite**
   - Call `publish_redline_doc` with the agreement `name` plus optional `title`, `library`, `redlineSummary`, and `riskNotes` to publish a structured redline/summary `Document` into Worksuite (`documentlibraries/default/create-document`).
   - If Worksuite is unbound or unavailable via the add-on identity (`available: false`), present the returned `previewMarkdown` cleanly so the operator can publish with their own Console session or copy/download the Markdown file.

## Safety & Guardrails

- Never forge signatures or invoke `sign_agreement` on behalf of a human signatory without explicit confirmation.
- Never alter contract body text silently after an agreement is `sent` or `signed` — doing so invalidates the frozen `documentSHA256` digest; draft an amendment or publish a Worksuite redline review instead.
- Never paste secrets, API keys, bank account numbers, or raw credentials into contract bodies, audit notes, or Worksuite redline documents.
