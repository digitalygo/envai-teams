---
status: completed
created_at: 2026-12-11
updated_at: 2026-12-11
files_edited:
  - ~/artifacts/din-din-local/teams-live.compose.yaml
  - compose.yaml
  - apps/control-plane/app/Services/ChatAttachments/DocxPdfRenderer.php
  - apps/control-plane/app/Services/ChatAttachments/DocxRenderedPdfInspector.php
  - apps/control-plane/app/Services/ChatAttachments/ProtectedOcrInputPreparer.php
  - apps/control-plane/app/Services/ChatAttachments/ProtectedOcrAttemptService.php
  - apps/control-plane/app/Services/Billing/SourceBindingValidator.php
  - apps/control-plane/database/migrations/2026_12_07_000004_add_docx_pdf_prepared_kind_to_chat_protected_ocr_attempts.php
rationale: Preserve uploaded Word documents while submitting only a validated PDF to Mistral for new protected chat attempts.
supporting_docs:
  - ../research/2026-12-11-din-din-docx-ocr-and-xlsx-preflight.md
  - ../../../docs/guides/chat-attachments.md
  - ../../../docs/contributing/protected-ocr-model.md
---

# Convert protected DOCX attachments before OCR

## Summary of changes

Implemented in the Envai Teams `feature/pii-anonymization` working tree. A new DOCX attachment keeps its original private bytes; the protected OCR worker asks its internal LibreOffice service to render a separate PDF. Only the validated PDF can be submitted. No BudgetMind or TXT/Markdown change is part of this operation.

## Technical reasoning

Direct DOCX submissions had [failed at the provider boundary](../research/2026-12-11-din-din-docx-ocr-and-xlsx-preflight.md). The new `docx_pdf` proof ties the prepared PDF's digest, size and page count to the authorized send and the original attachment revision. A still-eligible reservation can reuse the verified PDF without rendering it again. A conversion or verification failure stops before the paid call and cannot fall back to the original. Settlement still uses the provider-reported page count. Recognized historical attempts remain readable without authorizing another submission.

## Impact assessment

The change has been exercised in disposable stacks only. Activating it in the ordinary Din Din stack requires the incremental check-constraint migration, the private renderer and the configured protected OCR worker. Preserve diagnostic mounts and any parallel attachment-format changes during rollout. No shared database migration, provider call, deployment, commit, or push was performed. Once derived attempts exist, migration rollback intentionally refuses to remove their schema support; do not delete usage or provenance records to force a rollback.

## Validation steps

- Converted the 980-byte synthetic Word fixture with the pinned LibreOffice service and verified the expected text in the PDF. Conversion was real; Mistral was faked.
- Disposable suites: 202 tests (1,806 assertions) plus the separate PDF and DOCX conformance cases (113 and 111 assertions). These checked original-byte preservation, PDF-only delivery, failures before submission, and one debit on successful processing despite redelivery.
- Applied and reversed the migration on disposable PostgreSQL; verified refusal to downgrade while derived rows existed and preservation of historical direct DOCX rows. The [bounded OCR checker and mapped conformance](../../../docs/contributing/protected-ocr-model.md) passed, as did Pint and the independent quality and defensive security reviews.

## Pull request checklist evidence

- Branch: `feature/pii-anonymization`. No PR opened. No new public routes, Actions, Form Requests, Resources, or Eloquent models.
- Scoped tests, Pint, formatting, and updated configuration/documentation: complete. Changed executable-line coverage for the five application classes ranged from 83.72% to 100% in the merged isolated runs. The full repository-wide suite was not run and must not be reported as passed.
- BudgetMind Sail/Action-specific checks: not applicable; no BudgetMind files changed. The relevant [Teams guide](../../../docs/guides/chat-attachments.md) documents the behavior. No release or live-provider acceptance is claimed.

## Update 2026-12-11: local Din Din activation

Applied only the `docx_pdf` constraint migration to the ordinary local `envai-teams` database after checking that no turn or OCR job was running. Started the pinned internal LibreOffice renderer and recreated the protected OCR worker. The private overlay needed only a free subnet for the internal network; the previous overlay is backed up under `~/artifacts/din-din-local/private/docx-activation-20261211/`. Existing diagnostic mounts and attachment flags were preserved. The gateway and BudgetMind were not restarted.

The migration is recorded once and the constraint is validated. The renderer and worker are the only peers on the internal network. From the running worker the 980-byte synthetic DOCX produced an unencrypted one-page PDF with the expected text and the original checksum unchanged. No chat turn, provider request or charge was initiated by this check. Operational quality and defensive reviews passed. This verifies local activation, not a live Mistral response.
