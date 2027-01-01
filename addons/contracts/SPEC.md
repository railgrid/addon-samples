# addon-contracts Specification

Standalone, zero-external-key Contract Lifecycle Management (CLM) and tamper-evident e-signature add-on for Railgrid (`contracts.samples.railgrid.ai/v1alpha1`).

## Custom Resources (Cluster-Scoped)

### `ContractTemplate` (`contracttemplates`)
- **Spec:** `displayName`, `category` (`MSA` | `NDA` | `SOW` | `DPA` | `Employment` | `Vendor`), `bodyMarkdown`, `requiredRoles[]`, `defaultTermMonths` (1–120, default 12), `autoRenewDefault`, `tags[]`.
- **Status:** `agreementCount`, `activeCount`, `observedGeneration`, `conditions`.

### `Agreement` (`agreements`)
- **Spec:** `title`, `templateRef`, `counterparty`, `counterpartyEmail`, `owner`, `category`, `valueCents` (`int64`), `currency` (default `USD`), `state` (`draft` | `sent` | `partially_signed` | `signed` | `expired` | `voided`), `bodyMarkdown`, `signers[]` (`name`, `email`, `role`), `effectiveDate`, `expiresAt`, `autoRenew`, `renewalNoticeDays` (0–365, default 60), `documentSHA256`.
- **Status:** `signerCount`, `signedCount`, `chainValid`, `chainHeadHash`, `daysUntilExpiry`, `renewalRisk` (`none` | `upcoming` | `urgent` | `expired`), `observedGeneration`, `conditions`.

## PostgreSQL Schema (`migrations/0001_create_contracts.sql`)

Every table includes `workspace text NOT NULL` and is protected by the SDK's forced row-level security (`railgrid_workspace` policy with `USING` and `WITH CHECK`).

1. **`contract_signatures`**: `(workspace, id)` PK, `agreement_uid`, `agreement_name`, `signer_name`, `signer_email`, `signer_role`, `ip_hint`, `signature_text`, `document_sha256`, `prev_hash`, `entry_hash`, `signed_at`. `UNIQUE (workspace, agreement_uid, signer_email)`. Index `(workspace, agreement_uid, signed_at ASC)`.
2. **`contract_events`**: `(workspace, id)` PK, `agreement_uid`, `agreement_name`, `actor`, `event_type` (`created` | `sent` | `signed` | `voided` | `renewed` | `chain_verified`), `detail`, `created_at`. Index `(workspace, agreement_uid, created_at DESC)`.

## Cryptographic Tamper-Evident Hash Chain

- **Document Hash:** Canonical length-prefixed SHA-256 over `railgrid-contract-doc-v1`, trimmed `title`, trimmed `counterparty`, and LF-normalized `bodyMarkdown`.
- **Signature Chain:** Anchor `GENESIS` -> `entry_hash = SHA-256(railgrid-contract-sig-v1, prev_hash, agreement_uid, normalized_email, signer_role, doc_sha256, signature_text, signed_at_rfc3339)`.
- **Concurrency:** `AppendSignature` takes a per-`(workspace, agreement_uid)` transaction advisory lock and enforces strictly monotonic whole-second `signed_at` timestamps so chains never fork or reorder.
- **Verification:** `VerifySignatureChain` checks genesis anchoring, contiguous `prev_hash` linkage, and exact recomputed `entry_hash`.

## Verbs (POST-only, `{"input": ...}` envelope, `call.Allowed`)

- `agreements/send`: Freezes `documentSHA256`, transitions `draft -> sent`, logs `sent`.
- `agreements/sign`: Validates signer email on `spec.signers` & not yet signed, appends chained signature, transitions to `partially_signed` or `signed`, logs `signed`.
- `agreements/void`: Requires `reason`, transitions non-voided agreement to `voided`, logs `voided`.
- `agreements/renew`: Extends `expiresAt` by `termMonths` from `signed`/`expired`, optionally updates `renewalNoticeDays`, logs `renewed`.
- `agreements/verify-chain`: Re-verifies live PostgreSQL chain, logs `chain_verified`, updates status, returns `ChainVerificationResult`.

## Read Endpoints (GET-only, `call.Allowed`)

- `GET /overview`: KPIs and enriched agreement snapshot array.
- `GET /audit[?agreement=<name>]`: Signatures, events, and live `chainVerification`.
- `GET /renewals`: Expired, urgent (<=30d), and upcoming (<=90d) agreements sorted by `daysUntilExpiry`.

## MCP Tools (`call.Allowed`)

`list_agreements`, `get_agreement`, `create_agreement`, `send_agreement`, `sign_agreement`, `verify_signature_chain`, `get_upcoming_renewals`.
