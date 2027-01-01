# addon-contracts

![Railgrid Add-on](https://img.shields.io/badge/Railgrid-Add--on-6b48e8)
![SaaS Killer](https://img.shields.io/badge/Category-SaaS%20Killer-067246)
![Zero External Keys](https://img.shields.io/badge/External%20Keys-Zero-14152a)
![License](https://img.shields.io/badge/License-Apache%202.0-blue)

Commercial **Ironclad / DocuSign / PandaDoc** contract lifecycle management (CLM) add-on built natively on the Railgrid Add-on SDK (`contracts.samples.railgrid.ai/v1alpha1`). Manages contract templates, agreement lifecycles, **cryptographically chained SHA-256 tamper-evident e-signatures**, renewal ACV-at-risk calendars, immutable audit logs, CRM & Invoicing commercial correlation, Worksuite redline publishing, and a slide-over Legal / Deal-Desk Copilot — **with zero external SaaS keys**.

## Highlights

- **Cluster-scoped CRDs:** `ContractTemplate` (`contracttemplates`) and `Agreement` (`agreements`) with live status conditions and finalizer-driven PostgreSQL cleanup (`contracts.samples.railgrid.ai/audit`).
- **Tamper-Evident SHA-256 Signature Chain:** Every signature links `prev_hash -> entry_hash` anchored at `GENESIS`, serialized with per-agreement PostgreSQL advisory locks and verified on reconcile and on demand.
- **Forced Multi-Tenant RLS:** Every PostgreSQL row carries `workspace` and is isolated via `ENABLE` + `FORCE ROW LEVEL SECURITY` with `USING` and `WITH CHECK` policies verified under non-superuser roles.
- **Optional Railgrid Platform Integrations (`Uses`, all `Optional: true`):**
  - **Worksuite (`worksuite.railgrid.ai`):** Publishes Redline & Executive Contract Summary documents directly via virtual `documentlibraries/default/create-document` with graceful HTTP `200` `available: false` + `previewMarkdown` and a Console **"Publish with your session"** fallback (plus Copy / Download `.md`).
  - **Code (`code.railgrid.ai`):** Surfaces legal/template repositories and pull requests relevant to active contracts and DPA annexes.
  - **Agents (`agents.ai.railgrid.ai`):** Powers the right slide-over `<AgentThread>` **Legal / Deal-Desk Copilot** backed by the embedded `contract-ops` skill (`skills/contract-ops/SKILL.md`, `tags: [contracts, legal, renewals, clm]`).
- **Companion Cross-Addon Correlation (`ctx.fetch`):**
  - **CRM (`crm.samples.railgrid.ai`):** Matches agreements to live CRM Accounts & Deals ARR (`spec.arrCents / 100` & `spec.displayName`) and highlights contract-vs-ARR variance.
  - **Invoicing (`invoicing.samples.railgrid.ai`):** Surfaces live customer AR status, open balances, collected totals, and overdue invoice alerts.
- **RBAC-Gated Endpoints, Verbs & MCP Tools:**
  - Read endpoints (`GET`): `overview`, `audit` (with escaped `LIKE` search `?q=`), `renewals` (with ACV-at-risk & 6-month `renewalCalendar`), and `integrations`.
  - Verbs (`POST {"input": ...}`): `send`, `sign`, `void`, `renew`, `verify-chain`, and `publish-redline-doc`.
  - 9 MCP tools: `list_agreements`, `get_agreement`, `create_agreement`, `send_agreement`, `sign_agreement`, `verify_signature_chain`, `get_upcoming_renewals`, `get_integrations`, and `publish_redline_doc`.
- **Commercial CLM Console UI:** Connected Apps bar, `tabular-nums` Executive KPI strip, interactive **Renewal Calendar & ACV-at-Risk SVG Chart**, **Clause & Signature Stepper**, formula-safe RFC 4180 CSV export, `AgreementDetail` with linked CRM & Invoicing cards, Worksuite Redline modal, and slide-over `<AgentThread>` Legal Copilot drawer.

## Development & Verification

```bash
GOWORK=off go vet ./...
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_contracts?sslmode=disable" GOWORK=off go test -race -count=1 ./...
cd portal && npm test && npx vue-tsc --noEmit && npm run build
```

See [SPEC.md](SPEC.md) for the API, schema, and cryptographic specification.

---

*Independent open-source community add-on under Apache 2.0. Not affiliated with, endorsed by, or sponsored by Ironclad, DocuSign, PandaDoc, or Railgrid Inc.*
