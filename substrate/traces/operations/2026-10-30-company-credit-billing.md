---
status: completed
created_at: 2026-10-30
updated_at: 2026-11-13
files_edited:
  - apps/control-plane/tests/Feature/Http/Actions/v1/Model/IndexModelActionTest.php
  - apps/control-plane/tests/Feature/Database/Seeders/BillingCrossPlaneEnv101SeederTest.php
  - apps/execution-plane/internal/orchestrator/full_history_test.go
  - apps/execution-plane/internal/billing/env101_cross_plane_integration_test.go
  - apps/execution-plane/internal/orchestrator/wire_output_caps_test.go
  - docs/wiki.md
  - apps/control-plane/app/Console/Commands/ComputeModelMedians.php
  - apps/control-plane/app/Services/Billing/ModelCostMedianService.php
  - apps/control-plane/routes/console.php
  - apps/control-plane/tests/Feature/Console/Commands/ComputeModelMediansScheduleTest.php
  - apps/control-plane/tests/Feature/Console/Commands/ComputeModelMediansTest.php
  - apps/control-plane/tests/Feature/Services/Billing/ModelCostMedianTest.php
  - apps/control-plane/tests/Feature/Services/Billing/ModelMedianReservationTest.php
  - apps/control-plane/tests/Support/BillingMedianConcurrencyWorker.php
  - apps/control-plane/tests/Support/BillingMedianFixtures.php
  - apps/control-plane/tests/Unit/Services/Billing/Payments/StripeApiWireEncodingTest.php
  - apps/console/e2e/api-keys.spec.ts
  - apps/console/messages/it/apikeys.json
  - apps/console/messages/it/settings.json
  - apps/console/src/app/settings/company/billing/page.tsx
  - apps/console/src/app/settings/project/page.tsx
  - apps/console/src/components/apikeys/api-key-limit-dialog.tsx
  - apps/console/src/components/apikeys/api-key-limit-fieldset.tsx
  - apps/console/src/components/apikeys/api-keys-list.tsx
  - apps/console/src/components/apikeys/api-keys-manager.tsx
  - apps/console/src/components/apikeys/api-keys-view.tsx
  - apps/console/src/components/apikeys/create-api-key-form.tsx
  - apps/console/src/components/settings/billing-bookmark-redirect.tsx
  - apps/console/src/components/settings/project-settings-view.tsx
  - apps/console/src/components/settings/settings-breadcrumb.tsx
  - apps/console/src/lib/apikeys/api-keys-form-state.ts
  - apps/console/src/lib/apikeys/schemas.ts
  - apps/console/src/lib/tenancy/project-context.tsx
  - apps/console/tests/apikeys-fixtures.ts
  - apps/console/tests/apikeys-form-state.test.ts
  - apps/console/tests/apikeys-schemas.test.ts
  - apps/console/tests/apikeys-service.test.ts
  - apps/console/tests/apikeys-view.test.tsx
  - apps/console/tests/project-context.test.tsx
  - apps/console/tests/settings-billing-redirect-view.test.tsx
  - apps/console/tests/settings-billing-redirect.test.ts
  - apps/console/tests/settings-project-view.test.tsx
  - apps/control-plane/app/Actions/v1/ApiKey/StoreApiKeyAction.php
  - apps/control-plane/app/Http/Requests/v1/ApiKey/StoreApiKeyRequest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/ApiKey/StoreApiKeyActionTest.php
  - AGENTS.md
  - apps/console/e2e/test-chat.spec.ts
  - apps/console/messages/it/shell.json
  - apps/console/messages/it/test-chat.json
  - apps/console/src/components/shell/shell-nav.ts
  - apps/console/src/components/shell/shell-sidebar.tsx
  - apps/console/src/components/test-chat/test-chat-session.tsx
  - apps/console/src/i18n/messages.ts
  - apps/console/src/lib/test-chat/errors.ts
  - apps/console/src/lib/test-chat/events.ts
  - apps/console/src/lib/test-chat/reducer.ts
  - apps/console/src/lib/test-chat/transport.ts
  - apps/console/src/lib/test-chat/use-test-chat.ts
  - apps/console/tests/management-shell.test.tsx
  - apps/console/tests/test-chat-controller.test.tsx
  - apps/console/tests/test-chat-credential.test.tsx
  - apps/console/tests/test-chat-protocol.test.ts
  - apps/console/tests/test-chat-view.test.tsx
  - apps/control-plane/app/Actions/v1/Image/Generate.php
  - apps/control-plane/app/Jobs/AI/SubmitSynchronousImageGeneration.php
  - apps/control-plane/app/Services/AI/ProviderDispatcher.php
  - apps/control-plane/app/Services/Media/GenerationPurgeService.php
  - apps/control-plane/app/Services/Media/MediaBillingAggregateService.php
  - apps/control-plane/app/Services/Wiki/Conversion/ConversionAttempts.php
  - apps/control-plane/app/Services/Wiki/Conversion/ConversionRunner.php
  - apps/control-plane/app/Services/Wiki/UsageRecorder.php
  - apps/control-plane/bootstrap/app.php
  - apps/control-plane/bootstrap/providers.php
  - apps/control-plane/composer.json
  - apps/control-plane/composer.lock
  - apps/control-plane/routes/api.php
  - apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-chat-execution-model.md
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-streaming-interface.md
  - apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md
  - apps/control-plane/substrate/expectations/orchestration/EXP-one-chat-one-history-many-turns.md
  - apps/control-plane/tests/Unit/Contracts/OpenApiContractTest.php
  - apps/control-plane/tests/Unit/Jobs/AI/SubmitSynchronousImageGenerationTest.php
  - apps/control-plane/tests/Unit/Migrations/CompanyProjectTenancyMigrationRollbackTest.php
  - apps/execution-plane/internal/atp/scenario_test.go
  - apps/execution-plane/internal/atp/schema_test.go
  - apps/execution-plane/internal/chat/chat.go
  - apps/execution-plane/internal/chat/manager.go
  - apps/execution-plane/internal/decisions/openrouter.go
  - apps/execution-plane/internal/decisions/openrouter_test.go
  - apps/execution-plane/internal/gateway/capabilities.go
  - apps/execution-plane/internal/gateway/handlers.go
  - apps/execution-plane/internal/gateway/handlers_test.go
  - apps/execution-plane/internal/gateway/router.go
  - apps/execution-plane/internal/gateway/wiki.go
  - apps/execution-plane/internal/gateway/wiki_test.go
  - apps/execution-plane/internal/openrouter/policy.go
  - apps/execution-plane/internal/orchestrator/child.go
  - apps/execution-plane/internal/orchestrator/events.go
  - apps/execution-plane/internal/orchestrator/exa.go
  - apps/execution-plane/internal/orchestrator/lifecycle.go
  - apps/execution-plane/internal/orchestrator/loop.go
  - apps/execution-plane/internal/orchestrator/openrouter.go
  - apps/execution-plane/internal/orchestrator/provider.go
  - apps/execution-plane/internal/orchestrator/provider_usage.go
  - apps/execution-plane/internal/orchestrator/provider_usage_journal_test.go
  - apps/execution-plane/internal/orchestrator/runtime.go
  - apps/execution-plane/internal/orchestrator/session_test.go
  - apps/execution-plane/internal/orchestrator/tools.go
  - apps/execution-plane/internal/trace/writer.go
  - apps/execution-plane/internal/usage/postgres.go
  - apps/execution-plane/internal/usage/postgres_test.go
  - apps/execution-plane/internal/usage/postgres_unit_test.go
  - apps/execution-plane/internal/usage/recorder.go
  - compose.yaml
  - docs/agent-team-protocol.md
  - docs/contributing/console.md
  - docs/index.md
  - docs/openapi.yaml
  - infra/edge/edge-integration-test.sh
  - packages/contracts/events.json
  - packages/contracts/openapi.yaml
  - apps/console/e2e/billing.spec.ts
  - apps/console/messages/it/billing.json
  - apps/console/src/app/billing/page.tsx
  - apps/console/src/components/billing/auto-recharge-dialog.tsx
  - apps/console/src/components/billing/recharge-card.tsx
  - apps/console/src/components/billing/auto-recharge-section.tsx
  - apps/console/src/components/billing/billing-view.tsx
  - apps/console/src/components/billing/checkout-link.tsx
  - apps/console/src/components/billing/limits-section.tsx
  - apps/console/src/components/billing/spend-limit-editor.tsx
  - apps/console/src/components/billing/topup-dialog.tsx
  - apps/console/src/components/billing/transactions-section.tsx
  - apps/console/src/components/billing/wallet-section.tsx
  - apps/console/src/components/test-chat/chat-billing-banner.tsx
  - apps/console/src/lib/billing/form-state.ts
  - apps/console/src/lib/billing/money.ts
  - apps/console/src/lib/billing/schemas.ts
  - apps/console/src/lib/billing/service.ts
  - apps/console/src/lib/test-chat/billing.ts
  - apps/console/tests/billing-fixtures.ts
  - apps/console/tests/billing-form-state.test.ts
  - apps/console/tests/billing-funding.test.tsx
  - apps/console/tests/billing-limits.test.tsx
  - apps/console/tests/billing-money.test.ts
  - apps/console/tests/billing-page.test.tsx
  - apps/console/tests/billing-schemas.test.ts
  - apps/console/tests/billing-service.test.ts
  - apps/console/tests/billing-topup.test.tsx
  - apps/console/tests/billing-view.test.tsx
  - apps/console/tests/test-chat-billing.test.tsx
  - apps/control-plane/app/Actions/v1/Billing/CheckAdmissionBillingAction.php
  - apps/control-plane/app/Actions/v1/Billing/GetApiKeySpendLimitBillingAction.php
  - apps/control-plane/app/Actions/v1/Billing/GetProjectSpendLimitBillingAction.php
  - apps/control-plane/app/Actions/v1/Billing/GetWalletBillingAction.php
  - apps/control-plane/app/Actions/v1/Billing/IndexTransactionBillingAction.php
  - apps/control-plane/app/Actions/v1/Billing/QuoteTopupBillingAction.php
  - apps/control-plane/app/Actions/v1/Billing/ReceiveStripeWebhookBillingAction.php
  - apps/control-plane/app/Actions/v1/Billing/ReleaseBillingAction.php
  - apps/control-plane/app/Actions/v1/Billing/ReserveBillingAction.php
  - apps/control-plane/app/Actions/v1/Billing/SettleBillingAction.php
  - apps/control-plane/app/Actions/v1/Billing/SetupPaymentMethodBillingAction.php
  - apps/control-plane/app/Actions/v1/Billing/StoreTopupBillingAction.php
  - apps/control-plane/app/Actions/v1/Billing/UpdateApiKeySpendLimitBillingAction.php
  - apps/control-plane/app/Actions/v1/Billing/UpdateAutoRechargeBillingAction.php
  - apps/control-plane/app/Actions/v1/Billing/UpdateProjectSpendLimitBillingAction.php
  - apps/control-plane/app/Console/Commands/BillingPaymentsWorkerCommand.php
  - apps/control-plane/app/Events/Billing/CompanyPostedBalanceChanged.php
  - apps/control-plane/app/Http/Middleware/AuthenticateBillingService.php
  - apps/control-plane/app/Http/Requests/v1/Billing/CheckAdmissionBillingRequest.php
  - apps/control-plane/app/Http/Requests/v1/Billing/GetApiKeySpendLimitBillingRequest.php
  - apps/control-plane/app/Http/Requests/v1/Billing/GetProjectSpendLimitBillingRequest.php
  - apps/control-plane/app/Http/Requests/v1/Billing/GetWalletBillingRequest.php
  - apps/control-plane/app/Http/Requests/v1/Billing/IndexTransactionBillingRequest.php
  - apps/control-plane/app/Http/Requests/v1/Billing/QuoteTopupBillingRequest.php
  - apps/control-plane/app/Http/Requests/v1/Billing/ReceiveStripeWebhookBillingRequest.php
  - apps/control-plane/app/Http/Requests/v1/Billing/ReleaseBillingRequest.php
  - apps/control-plane/app/Http/Requests/v1/Billing/ReserveBillingRequest.php
  - apps/control-plane/app/Http/Requests/v1/Billing/SettleBillingRequest.php
  - apps/control-plane/app/Http/Requests/v1/Billing/SetupPaymentMethodBillingRequest.php
  - apps/control-plane/app/Http/Requests/v1/Billing/StoreTopupBillingRequest.php
  - apps/control-plane/app/Http/Requests/v1/Billing/UpdateApiKeySpendLimitBillingRequest.php
  - apps/control-plane/app/Http/Requests/v1/Billing/UpdateAutoRechargeBillingRequest.php
  - apps/control-plane/app/Http/Requests/v1/Billing/UpdateProjectSpendLimitBillingRequest.php
  - apps/control-plane/app/Http/Resources/v1/Billing/AutoRechargeResource.php
  - apps/control-plane/app/Http/Resources/v1/Billing/PaymentMethodSetupResource.php
  - apps/control-plane/app/Http/Resources/v1/Billing/SpendLimitResource.php
  - apps/control-plane/app/Http/Resources/v1/Billing/TopupCheckoutResource.php
  - apps/control-plane/app/Http/Resources/v1/Billing/TopupQuoteResource.php
  - apps/control-plane/app/Http/Resources/v1/Billing/TransactionCollection.php
  - apps/control-plane/app/Http/Resources/v1/Billing/TransactionResource.php
  - apps/control-plane/app/Http/Resources/v1/Billing/WalletResource.php
  - apps/control-plane/app/Jobs/ProcessAutoRechargeJob.php
  - apps/control-plane/app/Jobs/ProcessAutoRechargeTriggerJob.php
  - apps/control-plane/app/Jobs/ProcessStripeWebhookJob.php
  - apps/control-plane/app/Listeners/Billing/ArmAutoRechargeOnPostedBalanceChange.php
  - apps/control-plane/app/Models/BillingAutoRechargeSetting.php
  - apps/control-plane/app/Models/BillingMediaAggregate.php
  - apps/control-plane/app/Models/BillingNotice.php
  - apps/control-plane/app/Models/BillingReservation.php
  - apps/control-plane/app/Models/BillingSpendLimit.php
  - apps/control-plane/app/Models/BillingSpendPeriod.php
  - apps/control-plane/app/Models/BillingTopup.php
  - apps/control-plane/app/Models/BillingTransaction.php
  - apps/control-plane/app/Models/BillingWallet.php
  - apps/control-plane/app/Models/BillingWebhookReceipt.php
  - apps/control-plane/app/Providers/BillingPaymentsServiceProvider.php
  - apps/control-plane/app/Services/Billing/AutoRechargeService.php
  - apps/control-plane/app/Services/Billing/BillingConfig.php
  - apps/control-plane/app/Services/Billing/BillingException.php
  - apps/control-plane/app/Services/Billing/BillingLedger.php
  - apps/control-plane/app/Services/Billing/BillingMediaAggregateService.php
  - apps/control-plane/app/Services/Billing/BillingNoticeService.php
  - apps/control-plane/app/Services/Billing/BillingReservationService.php
  - apps/control-plane/app/Services/Billing/BillingTopupService.php
  - apps/control-plane/app/Services/Billing/BillingWalletService.php
  - apps/control-plane/app/Services/Billing/Data/AdmissionSnapshot.php
  - apps/control-plane/app/Services/Billing/Data/AutoRechargeSnapshot.php
  - apps/control-plane/app/Services/Billing/Data/MediaPurgeResult.php
  - apps/control-plane/app/Services/Billing/Data/NoticeRequest.php
  - apps/control-plane/app/Services/Billing/Data/NoticeSnapshot.php
  - apps/control-plane/app/Services/Billing/Data/ReservationContext.php
  - apps/control-plane/app/Services/Billing/Data/ReservationSnapshot.php
  - apps/control-plane/app/Services/Billing/Data/ReservationSource.php
  - apps/control-plane/app/Services/Billing/Data/ResetSchedule.php
  - apps/control-plane/app/Services/Billing/Data/SettlementEvidence.php
  - apps/control-plane/app/Services/Billing/Data/SettlementResult.php
  - apps/control-plane/app/Services/Billing/Data/SourceBinding.php
  - apps/control-plane/app/Services/Billing/Data/SpendLimitSnapshot.php
  - apps/control-plane/app/Services/Billing/Data/SpendPeriodSnapshot.php
  - apps/control-plane/app/Services/Billing/Data/TopupQuote.php
  - apps/control-plane/app/Services/Billing/Data/TopupSnapshot.php
  - apps/control-plane/app/Services/Billing/Data/VerifiedTopup.php
  - apps/control-plane/app/Services/Billing/Data/WalletSnapshot.php
  - apps/control-plane/app/Services/Billing/FinancialPolicy.php
  - apps/control-plane/app/Services/Billing/Integration/BillingIntegrationService.php
  - apps/control-plane/app/Services/Billing/Internal/BillingInternalService.php
  - apps/control-plane/app/Services/Billing/Internal/BillingInternalSignature.php
  - apps/control-plane/app/Services/Billing/Internal/BillingInvocationBinder.php
  - apps/control-plane/app/Services/Billing/Internal/BoundInvocation.php
  - apps/control-plane/app/Services/Billing/Internal/Quote/ConversionQuote.php
  - apps/control-plane/app/Services/Billing/Internal/Quote/ConversionQuoteService.php
  - apps/control-plane/app/Services/Billing/Internal/Quote/ImageGenerationQuoteService.php
  - apps/control-plane/app/Services/Billing/Internal/Quote/InvocationQuote.php
  - apps/control-plane/app/Services/Billing/Internal/Quote/InvocationQuoteService.php
  - apps/control-plane/app/Services/Billing/Internal/Quote/MediaGenerationQuote.php
  - apps/control-plane/app/Services/Billing/Internal/Quote/ToolQuoteService.php
  - apps/control-plane/app/Services/Billing/Internal/SpriteSettlementTariff.php
  - apps/control-plane/app/Services/Billing/Money.php
  - apps/control-plane/app/Services/Billing/Payments/AutoRechargeEpisodeArmer.php
  - apps/control-plane/app/Services/Billing/Payments/AutoRechargePaymentService.php
  - apps/control-plane/app/Services/Billing/Payments/AutoRechargeStateWriter.php
  - apps/control-plane/app/Services/Billing/Payments/AutoRechargeWorker.php
  - apps/control-plane/app/Services/Billing/Payments/BillingPaymentsConfig.php
  - apps/control-plane/app/Services/Billing/Payments/CompanyStripeCustomer.php
  - apps/control-plane/app/Services/Billing/Payments/Data/CheckoutSessionData.php
  - apps/control-plane/app/Services/Billing/Payments/Data/PaymentIntentData.php
  - apps/control-plane/app/Services/Billing/Payments/Data/PaymentMethodSetupResult.php
  - apps/control-plane/app/Services/Billing/Payments/Data/SetupIntentData.php
  - apps/control-plane/app/Services/Billing/Payments/Data/TaxCalculationData.php
  - apps/control-plane/app/Services/Billing/Payments/Data/TopupCheckoutResult.php
  - apps/control-plane/app/Services/Billing/Payments/Data/WebhookEventData.php
  - apps/control-plane/app/Services/Billing/Payments/PaymentMethodSetupService.php
  - apps/control-plane/app/Services/Billing/Payments/PaymentStateMachine.php
  - apps/control-plane/app/Services/Billing/Payments/StripeApi.php
  - apps/control-plane/app/Services/Billing/Payments/StripePayload.php
  - apps/control-plane/app/Services/Billing/Payments/StripeWebhookProcessor.php
  - apps/control-plane/app/Services/Billing/Payments/StripeWebhookReceiver.php
  - apps/control-plane/app/Services/Billing/Payments/StripeWebhookVerifier.php
  - apps/control-plane/app/Services/Billing/Payments/TopupCheckoutService.php
  - apps/control-plane/app/Services/Billing/Payments/TopupPaymentReconciler.php
  - apps/control-plane/app/Services/Billing/SourceBindingValidator.php
  - apps/control-plane/app/Services/Billing/SpendLimitService.php
  - apps/control-plane/app/Services/Billing/SpendPeriodCalculator.php
  - apps/control-plane/app/Services/Billing/TopupPricing.php
  - apps/control-plane/config/billing.php
  - apps/control-plane/config/billing_payments.php
  - apps/control-plane/config/billing_tool_tariffs.php
  - apps/control-plane/database/migrations/2026_10_30_000001_create_billing_tables.php
  - apps/control-plane/database/migrations/2026_10_30_000002_add_billing_payment_snapshots_and_wallet_financial_state.php
  - apps/control-plane/routes/billing-internal.php
  - apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md
  - apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md
  - apps/control-plane/tests/Feature/Commands/BillingPaymentsWorkerCommandTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/BillingNoticesContractTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/BillingServicePayloadContractTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/CheckAdmissionBillingActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/GetApiKeySpendLimitBillingActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/GetProjectSpendLimitBillingActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/GetWalletBillingActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/IndexTransactionBillingActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/QuoteTopupBillingActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/ReceiveStripeWebhookBillingActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/ReleaseBillingActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/ReserveBillingActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/SettleBillingActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/SetupPaymentMethodBillingActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/StoreTopupBillingActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/UpdateApiKeySpendLimitBillingActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/UpdateAutoRechargeBillingActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/UpdateProjectSpendLimitBillingActionTest.php
  - apps/control-plane/tests/Feature/Jobs/ProcessAutoRechargeJobTest.php
  - apps/control-plane/tests/Feature/Services/AI/ProviderDispatcherTest.php
  - apps/control-plane/tests/Feature/Services/Billing/BillingAutoRechargeTest.php
  - apps/control-plane/tests/Feature/Services/Billing/BillingConcurrencyTest.php
  - apps/control-plane/tests/Feature/Services/Billing/BillingConversionIntegrationTest.php
  - apps/control-plane/tests/Feature/Services/Billing/BillingEdgeCaseTest.php
  - apps/control-plane/tests/Feature/Services/Billing/BillingImageAdmissionTest.php
  - apps/control-plane/tests/Feature/Services/Billing/BillingMediaBillingTest.php
  - apps/control-plane/tests/Feature/Services/Billing/BillingMediaPurgeTest.php
  - apps/control-plane/tests/Feature/Services/Billing/BillingNoticeTest.php
  - apps/control-plane/tests/Feature/Services/Billing/BillingSpendLimitTest.php
  - apps/control-plane/tests/Feature/Services/Billing/BillingTombstoneTest.php
  - apps/control-plane/tests/Feature/Services/Billing/BillingToolQuoteTest.php
  - apps/control-plane/tests/Feature/Services/Billing/BillingTopupTest.php
  - apps/control-plane/tests/Feature/Services/Billing/BillingWalletLedgerTest.php
  - apps/control-plane/tests/Feature/Services/Billing/Payments/AutoRechargeEpisodeArmerTest.php
  - apps/control-plane/tests/Feature/Services/Billing/Payments/AutoRechargePaymentServiceTest.php
  - apps/control-plane/tests/Feature/Services/Billing/Payments/CompanyStripeCustomerTest.php
  - apps/control-plane/tests/Support/BillingConcurrencyWorker.php
  - apps/control-plane/tests/Support/BillingFixtures.php
  - apps/control-plane/tests/Support/BillingInternalFixtures.php
  - apps/control-plane/tests/Support/BillingInternalRequests.php
  - apps/control-plane/tests/Support/StripePaymentsFixtures.php
  - apps/control-plane/tests/Unit/Http/Requests/v1/Billing/BillingRequestAuthorizationTest.php
  - apps/control-plane/tests/Unit/Models/BillingModelsTest.php
  - apps/control-plane/tests/Unit/Services/Billing/DeploymentBillingConfigurationTest.php
  - apps/control-plane/tests/Unit/Services/Billing/BillingDataTest.php
  - apps/control-plane/tests/Unit/Services/Billing/BillingInternalSignatureTest.php
  - apps/control-plane/tests/Unit/Services/Billing/ConversionQuoteServiceTest.php
  - apps/control-plane/tests/Unit/Services/Billing/ImageGenerationQuoteTest.php
  - apps/control-plane/tests/Unit/Services/Billing/MoneyTest.php
  - apps/control-plane/tests/Unit/Services/Billing/Payments/BillingPaymentsConfigTest.php
  - apps/control-plane/tests/Unit/Services/Billing/Payments/PaymentStateMachineTest.php
  - apps/control-plane/tests/Unit/Services/Billing/SpendPeriodCalculatorTest.php
  - apps/control-plane/tests/Unit/Services/Billing/TopupPricingTest.php
  - apps/execution-plane/internal/billing/billing_notices_contract_test.go
  - apps/execution-plane/internal/billing/client.go
  - apps/execution-plane/internal/billing/client_test.go
  - apps/execution-plane/internal/billing/failure.go
  - apps/execution-plane/internal/billing/fakecontrolplane_test.go
  - apps/execution-plane/internal/billing/ledger.go
  - apps/execution-plane/internal/billing/ledger_test.go
  - apps/execution-plane/internal/billing/rates.go
  - apps/execution-plane/internal/billing/rates_test.go
  - apps/execution-plane/internal/billing/signature.go
  - apps/execution-plane/internal/chat/billing.go
  - apps/execution-plane/internal/chat/billing_test.go
  - apps/execution-plane/internal/gateway/billing.go
  - apps/execution-plane/internal/gateway/billing_test.go
  - apps/execution-plane/internal/orchestrator/billing.go
  - apps/execution-plane/internal/orchestrator/billing_notices_test.go
  - apps/execution-plane/internal/orchestrator/billing_quote_fixture_test.go
  - apps/execution-plane/internal/orchestrator/billing_session_test.go
  - apps/execution-plane/internal/orchestrator/billing_sprite_bounds_test.go
  - apps/execution-plane/internal/orchestrator/billing_test.go
  - apps/execution-plane/internal/orchestrator/billing_tools_test.go
  - apps/execution-plane/internal/orchestrator/provider_billing_test.go
  - apps/execution-plane/internal/usage/operation_test.go
  - docs/guides/billing.md
  - packages/contracts/billing-notices.json
  - packages/contracts/billing-quote.json
  - packages/contracts/billing-service-payloads.json
rationale:
  - On 2026-11-13, repair the PR 58 test failures without weakening the production seeder database guard or provider request assertions.
  - On 2026-11-12, remove the user-rejected billing output-token cap from Go provider requests without changing median reservations, credit admission, price controls, or actual-cost settlement.
  - On 2026-11-01, correct the first published billing commit's console formatting and five Go lint findings without changing financial or authorization behavior.
  - On 2026-11-01, remove redundant payment UI explanations and Stripe Tax branding and hide reserved credit in the company page, without changing internal holds, tax computation or financial consent.
  - On 2026-11-01, replace theoretical maximum LLM holds with pure model-median actual request costs or a 1 EUR fallback, retaining distributed PostgreSQL reservation and full actual settlement under the explicitly accepted overage risk.
  - Implement company EUR credit, project and key spend caps, Stripe top-ups and opt-in automatic recharge in code, with Laravel as the only money authority and the Go gateway limited to scoped, HMAC-proven admission, reservation, settlement and release calls.
  - Apply the user-confirmed ENVAS-22 decision that a USD cost number becomes the same EUR number with no FX and no consumption margin.
  - Keep every financial surface implemented but inactive by default; real activation needs separate operator approval.
supporting_docs:
  - https://github.com/digitalygo/envai-teams/pull/58
  - substrate/traces/operations/2026-08-24-chat-execution-model.md
  - substrate/traces/plans/2026-11-01-model-median-credit-reservations.md
  - substrate/traces/research/2026-10-31-live-billing-without-reservations.md
  - substrate/traces/plans/2026-10-30-company-credit-billing.md
  - substrate/traces/plans/2026-10-31-billing-console-simplification.md
  - substrate/traces/plans/2026-10-31-credit-settings-contexts.md
  - substrate/traces/plans/2026-10-31-stripe-topup-form-encoding.md
  - substrate/traces/research/2026-10-29-company-credit-spend-limits.md
  - apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md
  - apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - docs/guides/billing.md
  - docs/contributing/console.md
  - packages/contracts/openapi.yaml
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - ENVAS-22
---

# Company credit, spend limits and Stripe top-ups

The initial sections record the original code-only delivery. The later explicitly authorized demo activation is recorded in the dated update below; earlier statements that the demo was unchanged describe that initial delivery only.

## Summary of changes

Company credit, spend caps and Stripe top-ups are implemented and tested in code on `feature/user-company-projects`. They are not deployed and not activated. No live Stripe account was used; only mocked and fixture-based tested code ran.

Delivered scope:

- One EUR wallet per company. Project and key caps reset by calendar period or are lifetime, and zero or none are valid values.
- Numeric USD to EUR valuation (for example 0.003 USD becomes 0.003 EUR), no FX and no added consumption margin.
- Top-up with a 550 bps (5.5%) fee: nominal credit 100 costs 105.50 before Stripe Tax. Applicable tax is added to nominal plus fee; the wallet receives only nominal credit, never the fee or tax.
- Automatic recharge is opt-in. The recharge amount is at least 10 EUR and the user-selected threshold is at least 5 EUR. It triggers strictly below that threshold on posted balance, with one attempt per crossing episode and at most one in-flight automatic payment per company. It can be disabled at any time, including while a payment is pending, without reversing an already authorized payment.
- Stripe SDK 22.1 is used for official raw-body webhook signature verification. Other Stripe calls use the Laravel Http REST client, pinned and mockable, isolated from global SDK state.
- Laravel holds all money in PostgreSQL. Go has no money SQL and uses scoped HMAC source-proof calls (original payer) before a paid reservation bounded by `maxTokens`, `maxPrice` per million units and the Sprite physical deadline.
- Unknown-outcome reservations have no automatic TTL release. Go persists proven not-submitted calls as cancelled without a cost observation and releases their holds. Reconciliation never repeats a paid provider operation; ambiguous outbound work stays held.
- Individual media financial markers are purged with the generation graph after 2 hours, keeping only allowed aggregates and any unresolved aggregate holds.
- Public project/key remaining amounts are nonnegative, while accounting preserves real negative residuals. Company notices contain no balance details. ATP v3 uses a null turn ID before admission and the real turn ID mid-turn, creates no fake completion, and leaves reads, SSE and Stop available. Funding never automatically resends a refused message.
- The console adds billing screens (company credit, top-up, automatic recharge, project and key caps) and a test chat billing banner, hardened in the UI.

## Technical reasoning

- Single money authority in Laravel keeps ledger mutations idempotent and auditable; the gateway cannot create or alter money.
- HMAC source proof ties each reservation to the original payer and prevents replay across projects or keys.
- Bounding reservations before paid work caps exposure when usage is unknown.
- Fail-safe release rules: only a proven no-call may release a hold. An unknown outbound call never becomes zero cost.
- Automatic recharge stays disable-able at any time because consent withdrawal must not depend on payment state; already authorized intents are not cancelled, and the UI copy says so.
- The Stripe REST client through Laravel Http avoids global SDK state and allows isolated tests. The SDK is used only for webhook signature verification.
- Alternatives rejected: FX conversion or consumption margin (the user decided otherwise), money SQL in Go, and data migrations for demo data (seeders only; none added).

## Impact assessment

- Schema: two incremental migrations, `2026_10_30_000001_create_billing_tables.php` and `2026_10_30_000002_add_billing_payment_snapshots_and_wallet_financial_state.php`. Nothing was migrated on the demo.
- API: new Action-first billing endpoints plus four private internal routes, synchronized in `packages/contracts/openapi.yaml` and the `docs/openapi.yaml` mirror. The v2 contract stays frozen.
- Contracts: billing quote, notices and service payload JSON schemas; ATP v3 event updates.
- Directives and expectations: new billing DRC and EXP, plus updates to tenancy, auth, execution plane, chat model, streaming and related EXP files.
- Dependency: Stripe SDK 22.1 is the only new dependency.
- Activation stays off. Three versioned flags and secrets, tax code URLs and tariffs need operator setup and separate approval. See [docs/guides/billing.md](../../../docs/guides/billing.md).
- No commit, push or PR was made. Pre-existing `.ai-telemetry`, the binary `coding-load-test` and preexisting research were preserved. The demo (eight healthy services) is unchanged: no migration, reset, user, key, password, secret, env or image change.
- Out of scope: treating an autoricarica toggle as a refund of an already authorized payment, new free credit, `migrate:fresh` and data migrations. Confirmed full refunds/disputes still use the implemented compensating financial movements.

## Validation steps

Results below were independently reproduced by the leader with synthetic private test configuration, no real credentials and no paid calls. Real application `.env` contents were not read or modified.

- PHP: full Pest 4310 passed, 22761 assertions, with one pre-existing opt-in skip. Broader financial, upstream and contract run 708 passed, 5035 assertions on source-v31. Pint 1304 passed.
- Go: all 37 packages pass with full race and vet. Two selected real PostgreSQL tests pass with zero skips, confirming no-call with zero cost observations and deduplication. Other opt-in PostgreSQL/live tests are not represented as executed.
- Node debug UI: 170 passed.
- Console: six cached root targets passed with 1409 unit tests, 120 Playwright tests and 17 exported routes.
- Delta coverage: PHP 4789/5399 executable lines (88.70%, Clover); Go 824/972 statements in blocks intersecting changed production lines (84.77%, union of full race and selected real PostgreSQL profiles); console UI 668/729 statements (91.63%, Istanbul). Every modified/new Action, Form Request and Resource is at or above 90%. Raw HTML, Clover and Go profiles are hashed and retained privately outside the repository.
- Visual fallback: Browser Use was not connected, so an offline Playwright run (43 assertions, four PNGs read at desktop 1440 and mobile 320) showed nominal 100 becoming 105.5 plus VAT, zero wallet requests for an assigned user, and zero paid or outbound counters. The disable test ran last in the E2E.
- Quality gate: the primary reviewer returned FAIL with four real bugs, each fixed and verified. Fallback B then returned an inline PASS on manifest `10b062d16527e2672fe54622d68d57244be124175a4db8391254013aa92286c7` with rule pack `f486b7cb217450f8517d366d5a98254b7c4e3f2397ce27b3b2ed5692174927ef`.
- Security gate: fallback B returned an inline PASS on correction manifest `84cd0c90d4c6c5261ce3e19acd3598e7cc976552db59e2bbd49cc9f77377444b`. The primary's promised report files were never written. That false claim was recorded and its useful analysis preserved before B ran, so this is not verdict shopping. The parent persisted both inline verdicts in private review files.
- Cleanup: private PHP project down with volumes disposed (zero containers, networks and volumes), Node preview stopped, four private cache directories removed after raw HTML coverage was archived.
- Documentation checks: static only (markdown structure, link targets); tests and coverage are N/A for the documentation edits.
- Private evidence, outside the repository: `delta-coverage-closure.json`, `resource-cleanup-closure.json`, `reviews/quality-v2.md` and `reviews/security-v2.md` under the private cache of this task.

## Update 2026-10-30: authorized local demo activation

### Summary of changes

The user explicitly requested activation on the preserved local demo. Company credit is now active at `/console/billing/`, with ten healthy services. Stripe payment readiness remains false because test credentials and the Stripe Tax classification have not been supplied. No payment or free credit was created.

### Technical reasoning

Both existing billing migrations were applied once. The first rollout stopped on an incomplete offline Composer cache and recovered. A later host-vendor rename was refused by filesystem permissions. Rather than introduce sudo or chown, the final profile mounts a verified, lock-exact dependency artifact read-only into the three PHP services. The host vendor remains unchanged. An explicit after-DDL resume preserves the failed journals and backups and never reruns or rolls back schema.

The private test runner now blocks unmocked subprocess execution and detects changes to the real operational journal/recovery files. This closes a defect where tests could exercise recovery and overwrite evidence. Changed app container identities were reconciled against the exact old images and profile configuration; five foundation service identities remain original. A legitimate human login during the rollout is preserved with an immutable audit-prefix and strict append proof.

### Impact assessment

- Local profile and operational artifacts: `/home/lorenzo/.cache/envai-demo-billing-20261030`; no private values committed or printed.
- Secret configuration: `billing.secrets.env`, mode 0600, contains the names `STRIPE_SECRET`, `STRIPE_WEBHOOK_SECRET`, and the generated `ENVAI_BILLING_SERVICE_SECRET`. Stripe values remain empty. Non-secret flags, return URLs, and the still-unset tax code live in `billing.overlay.yaml`.
- Dependency artifact: `runtime-vendor`, 173 approved locked packages including Stripe 22.1.0. Eighteen stale dependency versions synchronize to the existing lock; Stripe is the only added package. Host vendor remains at its original 172 packages and hash.
- Laravel and Go enforcement are enabled together; cache and queue use the existing database tables. Queue and scheduler are new non-root services. No Go financial DML permission, user/key/password change, seed, reset, or historical financial backfill.
- No Stripe CLI installation/login/tunnel, card save, real provider call, payment, commit, or push. Authenticated HTTP 402/SSE/Stop smoke remains unperformed; source regression coverage is not presented as a live test.

### Validation steps

- Parent: 209 guarded tests repeated, 4157/4787 executable operation lines covered (86.84%); conservative 85.13% also counts all 96 added guard-script executable lines as uncovered.
- Parent: 289 Pest tests and 2894 assertions on isolated PostgreSQL 18 testing, Pint 1305 files, and three Go billing/gateway/chat packages with race detection passed. Repository configuration declarations have coverage N/A, with explicit activation/default/false/readiness tests.
- Final quality-a and focused security-b PASS on manifest `6c8d533488004d4a98e1044b6830c2b2ab0b6f0f91ba2620260e3fa2cbef17ef`, with 41 current/frozen files. Earlier failures and rejected claims remain in the [living plan](../plans/2026-10-30-company-credit-billing.md).
- Successful run `69c3a59718c7ec4a`: complete, failure null. Parent reran `demo-billing-verify` and `demo-billing-readiness` at 23:29: ten health checks passed; both billing flags true, cache/queue database, HMAC match true, livemode false, payments_configured false. Each PHP dependency bind is read-only and points to the dedicated artifact.
- Preserved baseline: 53 business tables/3112 original rows and filesystem 8 tables/5 rows, plus the one validated human auth.login append. Ten billing tables empty, pending migrations zero, Go grants unchanged at 52 table/12 column grants and zero billing grants. No turn, completion, notice, provider call, or payment created by the rollout.
- Private PostgreSQL test project stopped and removed, with no containers or volumes remaining. Ten user-requested persistent demo services remain running; their dependency artifact, configuration, and recovery backups are retained.
- Operator instructions and Stripe CLI forwarding commands are in the [billing guide](../../../docs/guides/billing.md). Documentation-only closure changes require static checks, not a new executable gate.

## Update 2026-10-31: concise billing console

### Summary of changes

The user supplied two visual references and requested less explanatory text. The page now emphasizes available credit, two side-by-side recharge and automatic-recharge cards, compact transactions, and a collapsed spend-limit section. Purchase and automatic-recharge configuration use focused native dialogs. Italian, EUR, and the existing Envai theme remain unchanged; unsupported crypto, promotion and invoice features were not copied.

### Technical reasoning

Only presentation and progressive disclosure changed. Server-derived prices, exact money formatting, scope and draft guards, trusted checkout URLs, explicit consent, minimum automatic amounts, and disabling during pending/unknown payment states remain. Assigned users still access their own read-only limits without wallet requests. Required automatic-charge terms are accessible inside the settings dialog rather than repeated on the main page.

### Impact assessment

- Changed only eight billing components, Italian billing messages, four unit test files and the billing E2E spec. No financial service, API, schema, auth, global UI, dependency, lock, backend or data changes.
- New console image `envai-console-demo-20261022-console:billing-ui-20261031`, immutable image `cdc44a0269325a8220604c9ebd9ee8ad5aa38cb24a657c8921f413dff3d5387e`.
- Only the console container was replaced. The canonical private overlay retains the new image/export/hash labels, with the previous block backed up. The other nine services, billing flags and dependency mounts are unchanged.

### Validation steps

- Parent independently ran all six root console checks: lint, format, TypeScript, 1418 unit tests, static build with 17 routes, and 120 Playwright tests. No test was skipped or deleted to obtain a pass.
- Delta coverage is 99/110 Istanbul statements whose spans intersect added/modified lines (90%); all statements in new component files are included. Raw coverage and HTML retained. Private verification scripts passed 78 functional tests with 266/299 logical Bash command lines covered (88.96%); physical multiline jq/awk rows are not independently executable commands.
- Actual Browser Use fixture capture on loopback: dark desktop 1440, mobile 320, purchase quote 100 to 105.50 before VAT, automatic configuration dialog and limits disclosure. Four PNGs inspected by the leader. Zero external requests, financial mutations, cookies or auth headers; one mocked quote, not a real checkout or payment.
- Quality-a PASS on frozen manifest `2dfa7c144c6251c2161d2a5f89e75a3f35799245a09b67244d8b3188e136c057`, with all 28 current/frozen files rechecked by the parent after deployment. Security review N/A for this frontend-only delta without auth/API/secret changes.
- Parent confirmed console healthy as non-root 65534 with read-only root, HTTP `/console/billing/` 200, and all nine other services identical by ID, image, mounts and ports. Billing readiness remains valid. Ten persistent services remain running, while the preview server on 4175 and all temporary tooling containers are stopped.
- Detailed ledger: [Billing console simplification plan](../plans/2026-10-31-billing-console-simplification.md). Private evidence: `/home/lorenzo/.cache/envai-billing-ui-20261031/evidence/`; the verified export is retained because the canonical demo profile references it.

## Update 2026-10-31: credit settings by company, project and key

### Summary of changes

The user requested a cap in the key creation dialog, the project cap in general project settings, and company billing in company settings. Those changes are active on the local demo. Existing key caps remain accessible from a selected key's limit dialog; assigned users see read-only limits and retain ordinary key creation.

### Technical reasoning

The existing POST api-keys endpoint accepts an optional strict spend_limit object. Key issuance, cap and period commit in one PostgreSQL transaction using the existing billing ledger and financial policy; a refusal rolls everything back before any token is returned. This avoids a separate create-then-PUT window without adding an endpoint, schema, dependency or principal. Blank in the form omits the object; zero is an explicit zero cap. Only company admins and super admins configure it.

Company financial links carry only company scope, project settings carry both IDs, and legacy billing bookmarks redirect to the appropriate context. No personal ownership, BYOK, company CRUD or member management was added. The existing native dialog, exact-decimal helpers, server-managed cap rights and ephemeral token handling are reused.

### Impact assessment

- New console routes: /console/settings/project/ and /console/settings/company/billing/. Key creation stays on /console/api-keys/. Wallet, recharge and transactions are no longer mixed with cap configuration.
- Existing StoreApiKeyAction and StoreApiKeyRequest, focused tests and the mirrored OpenAPI request contract changed. No migration or financial service changed.
- Only the console container was replaced with credit-settings-20261031, image 378e1d560a65ecd75d0eed786dcd781ec5b760683b67464b412943c5ccd4766f. Nine other container identities, images, mounts and ports were preserved. The PHP source is already bind-mounted read-only with timestamp validation enabled, so no PHP restart or vendor replacement was needed.
- Only the canonical private overlay's console block was updated, with backup and old image/export retained. Data, flags, roles, keys, payment readiness and provider settings were not modified by QA or rollout. No real key, payment or paid provider call was created for testing.

### Validation steps

- Parent independently ran all six root console checks: 1470 unit tests, 129 browser tests, lint, format, TypeScript and static export passed. Executable-line coverage across all changed/new production UI files is 412/417 (98.80%, conservative superset rather than an exact changed-line-only metric); all new components are fully covered.
- Parent ran 220 scoped API key, cap, policy and contract Pest tests with 2032 assertions against isolated PostgreSQL testing after preflight. Clover covers Action 28/28 and Request 17/17 (100% each), Pint passes 1305 files. One Pest read-only vendor-cache warning and a generic Xdebug summary warning are recorded; valid PCOV Clover was separately parsed. No test was deleted or skipped to pass.
- Private runner cleanup and coverage-invocation fixes preserve strict source/test/migration guards and resource ownership. Six focused helper regressions pass; 78 Bash helper tests pass with 88.96% logical command coverage. Failed source-drift and disabled-driver attempts remain in private logs.
- Quality-a and focused read-only security-a both returned PASS on manifest 0313d9bb5a7a04e092fcc15a44c9fe60a236c54cf4b1b7e1576dcb3f62ccd106. All 42 reviewed files still matched after deployment. Non-blocking advisories concern the cap fieldset while billing is off (server refuses and rolls back) and the existing uncapped reset frequency parameter.
- Leader Browser Use verified the production export with loopback API fixtures at desktop 1440 and mobile 320, including dialog focus, calendar controls, settings contexts and no horizontal overflow. Four PNGs were read. Exactly one mocked key creation occurred, with zero real financial or outbound calls, auth headers or cookies; visual fixture success does not replace the server-side date validation tests.
- Parent confirmed ten healthy persistent services and HTTP 200 plus byte-identical exported HTML for all three live pages. PostgreSQL test containers, network and volume were removed; preview 4176 stopped, with no 4175/4176 listeners. No commit or push.
- Detailed evidence and limitations: [Credit settings contexts plan](../plans/2026-10-31-credit-settings-contexts.md). Private logs, Clover, Istanbul, PNGs and deployment proofs: /home/lorenzo/.cache/envai-credit-settings-20261031/evidence/. Documentation-only closure updates use static checks; executable coverage is N/A for those edits.

## Update 2026-10-31: operator-provided Stripe test configuration reload

### Summary of changes

After supplying the Stripe test credentials and tax code and starting Stripe CLI, the user explicitly authorized step 4 of the [Stripe demo setup guide](../../../docs/guides/stripe-demo-setup.md). The existing root Make target ran once, exit 0. Payment configuration readiness is now true; no payment or Stripe API validation was performed.

### Technical reasoning

The existing reload validates secret-file ownership, mode 0600, approved variable names, test-only key classification and the existing HMAC format before checking operational schema through SELECT queries. Additional sanitized checks confirmed a non-placeholder webhook secret, tax-code format and unchanged HMAC across all four existing services. No secret was regenerated, printed or copied to repository files. The already-reviewed runtime and configuration loader were reused without source changes.

### Impact assessment

Only control-plane, queue, scheduler and gateway were recreated. The console image credit-settings-20261031, PostgreSQL, fake filesystem, PgBouncer, Redis denylist and edge kept their original container IDs, images, mounts and ports. The operator's Stripe CLI process was left running. No migration, seeder, build, reset, free credit, key issuance, Stripe login or provider/payment call was initiated. Existing user configuration bytes and business data were preserved.

### Validation steps

- Parent independently reran the root Make read-only readiness target: ready and payments_configured true; Laravel billing/payments and Go billing enabled; test_mode true, livemode false; HMAC match true, cache and queue database.
- Parent compared current Docker metadata against the sanitized pre-reload snapshot: exactly four new container IDs, six preserved, identical images/mounts/ports for all services, ten healthy. All 42 previously reviewed application files still matched their hashes.
- Focused operational quality-a PASS and security-a PASS, response-only against sanitized pre/post evidence. These confirm safe loading and scope, not valid Stripe credentials or end-to-end webhook delivery.
- Executable tests and coverage N/A: no source or verification code changed; deterministic checks are lifecycle, preservation, test-only configuration, HMAC and readiness smoke checks. Documentation closure uses static Markdown/link/whitespace checks.
- Private evidence: /home/lorenzo/.cache/envai-stripe-reload-20261031/metadata/. The root Make target also updates private secrets-reload.json, reload-operational-schema.json and readiness.json under the existing billing profile. No raw secrets are stored in those reports. No temporary test resources were started; all ten requested persistent demo services and the operator's CLI remain running.

## Update 2026-10-31: Stripe form boolean encoding

### Summary of changes

The user reported billing_stripe_error on a 100 EUR top-up using the current quote version. The shared Stripe POST client now encodes boolean leaves as literal true/false strings before form serialization, instead of Guzzle's 1/0. The body and financial policy did not need changing.

### Technical reasoning

A local capture of the original client showed automatic_tax and tax_id_collection encoded as 1. Read-only Stripe GET comparisons rejected 1/0 as Invalid boolean and accepted true/false; test authentication, the pinned API version and Stripe Tax settings were valid. Customer creation had succeeded but the two user attempts had no Checkout Session. The historical exact error response and request ID cannot be recovered because the client intentionally discards raw provider errors.

The production change is six lines using native array_walk_recursive on the local POST parameters. Non-boolean values, nested lists, exact decimal strings, header/authentication, idempotency, redirect policy, timeouts, error privacy and retry behavior remain unchanged. No SDK global transport or new dependency was introduced. Existing permissive filter_var checks were strengthened to inspect actual request body bytes.

### Impact assessment

The shared correction covers manual top-up, card setup and automatic PaymentIntent calls. No API contract, migration, schema, UI, fee, tax rule, user configuration or account rights changed. Failed top-ups remain cancelled and were not replayed or credited. The code is already visible in the demo's read-only source bind; no container restart or image replacement was needed. The operator's Stripe CLI remains running.

### Validation steps

- Parent independently ran the full scoped billing/payment suite on disposable PostgreSQL testing: 282 tests, 1915 assertions, zero skips. Pint passes 1306 files. Clover covers all four added executable statements (100%) and 52/60 statements in the entire client (86.67%). The known read-only Pest vendor-cache warning and generic Xdebug summary warning are recorded; PCOV Clover is valid.
- First run exposed five private-runner missing-file failures and one new incorrect setup fixture ID expectation. Three precise read-only contract/compose binds and their exact allowlist entries were added to the private runner; two regressions cover source/permissions, with eight helper tests passing. The setup test now checks the generated ID from the persisted receipt, without weakening idempotency or consent assertions. No test was removed or skipped.
- Quality-a and focused security-a PASS on manifest 692311800adceac6d41b8d1c7add62945928ae3ad5f5cad738198dc04fbbabf2, five application/test files and three private verification files. Parent rechecked all eight hashes after verification.
- A local fake-only runtime capture confirms literal true/false with a synthetic key confined to one PHP process; no network, Stripe POST or payment is involved. Parent independently confirms the loaded client hash 9326505a1ec3ff8cde26ad187ed32c4e393e3245fc2a77700601d5dc4b4547c5 and OPcache timestamp validation enabled. All ten services remain healthy with unchanged identities, and test containers, network and volume were removed.
- No real Checkout or payment was submitted after the fix. The user may retry explicitly; successful end-to-end payment remains unclaimed. Raw diagnostics, failure logs, Clover and preserved prior verification evidence are under /home/lorenzo/.cache/envai-stripe-topup-error-20261031/. Detailed evidence: [Stripe form encoding plan](../plans/2026-10-31-stripe-topup-form-encoding.md). No commit or push.

## Update 2026-10-31: Endive compatibility and verified test Checkout

### Summary of changes

The user still received the generic error after the boolean correction and explicitly authorized creation of one test Checkout Session without card entry or payment confirmation. The actual Stripe response identified a separate breaking change: payment_method_types is no longer accepted on Checkout Session creation in API 2026-09-30.endive. The Checkout flow is now corrected and a single test Session was successfully created and independently read back.

### Technical reasoning

The [official Endive migration](https://docs.stripe.com/changelog/endive/2026-09-30/remove-payment-method-types-checkout-sessions) supports allowed_payment_method_types, which filters the compatible subset while preserving the configured card-only restriction. Removing the filter and trusting the broader Dashboard configuration would have changed intended behavior. Both manual-payment and card-setup builders now send the new allowed list; the direct PaymentIntent path of automatic recharge is unchanged. Both also request customer_update.name=auto alongside address=auto, as documented for [tax ID collection on existing customers](https://docs.stripe.com/tax/checkout/tax-ids). No API downgrade, account/PMC configuration change, new dependency, fee change or broader payment methods were introduced.

The first diagnostic callback incorrectly expected two response arguments where Guzzle passes one. Its unknown result was reconciled through a customer/time/metadata-scoped exhaustive GET to zero sessions before any further action. An idempotent replay with the original payload and key then returned the actual 400 for payment_method_types. The corrected private probe is tested through the complete Guzzle/Laravel middleware pipeline with 400 and 200 responses, including the distinction between outgoing allowed_payment_method_types and response payment_method_types. Only then was the corrected live test attempted.

### Impact assessment

Four production lines changed across TopupCheckoutService and PaymentMethodSetupService; their two existing tests were strengthened. Incoming API contracts, pricing, quote version, human financial rights, privacy, idempotency and public error behavior stay unchanged. The boolean encoding fix remains in place. No configuration variables need changing.

One authorized Session and one matching local pending top-up were created in Stripe test mode, without card details, PaymentIntent confirmation, credit, charge or reversal. Existing cancelled attempts were not repurposed or credited. The session remains open/unpaid and can expire through the ordinary lifecycle. No service, image or user-owned Stripe CLI was restarted by this correction.

### Validation steps

- Parent reran all 282 scoped billing/payment tests, 1915 assertions, zero skips; Pint passes 1306 files. Delta coverage is 2/2 executable statements in each modified builder (100%); whole-file coverage is 101/108 and 44/48. The known read-only Pest coverage-cache warning remains documented; valid PCOV Clover was inspected independently.
- Quality-a and focused security-a PASS on frozen manifest d162fe53cebbfe523ac1f663c0cc672913e0f29ed7ce2f21ffd92b2004223480 (four application/test files and private probe). Parent independently ran the full fake pipeline, both response branches and eleven guard rejections, with zero network/DB mutations. The probe SHA is 0069089cd3561213f03a63541b43b050ad375125192394770be940a3cf192ed6; its GO flag prevents accidental execution and is not an API credential.
- The approved actual domain flow returned Stripe HTTP 200, request req_jXYMWnItCk2QIU, with exactly one session, matching customer/company/top-up metadata, card-only methods and EUR subtotal 10550 for nominal credit 10000. Session state is open/unpaid, Checkout URL present but not logged, local row pending with Session ID, credited_at null. Wallet and ledger stayed unchanged. No second request followed success.
- Parent then independently retrieved the stored Session with a read-only Stripe GET. All checks passed: stored ID, test mode, open/unpaid state, card-only list, EUR, subtotal, company/top-up metadata, local pending state and no credit/reversal. All five reviewed file hashes remained unchanged. Ten services healthy; private PostgreSQL containers and volumes removed. No actual payment or end-to-end credit/webhook success is claimed.
- Sanitized evidence and Clover are under /home/lorenzo/.cache/envai-stripe-topup-error-20261031/checkout-api-migration/, especially probe/live-result.json and verification/leader-session-readback.json. The living [Stripe Checkout correction plan](../plans/2026-10-31-stripe-topup-form-encoding.md) preserves the failed diagnostic attempts and corrected completion claim. No commit or push.

## Update 2026-11-01: model-median reservation holds

### Summary of changes

The user explicitly retained distributed credit holds but replaced the theoretical full-model-window estimate with the median actual request cost per model, falling back to 1 EUR when no median exists. This supersedes the original maximum-quote policy for OpenRouter LLM calls only. The statistical cache has been initialized on the existing demo; no credit or charge was created.

### Technical reasoning

The Envai BE repository was inspected read-only. Its six-hour median cache informed the update, but neither its float arrays, consumption multiplier nor conservative fallback charges were copied. Envai Teams computes exact NUMERIC medians from one canonical, known provider-reported USD/EUR cost per terminal OpenRouter invocation, grouped by requested_model. Quotes, unknown costs, tools and media are excluded. A known cost on an outcome_unknown invocation remains eligible; an unknown outcome and an unknown cost are different facts.

The new service uses a shared six-hour cache, cold-cache recomputation and the scheduled billing:compute-model-medians command. Explicit refresh fails if cache publication fails; lazy quoting may still use the successfully computed DB map. Existing holds freeze their original amount across median updates and replays. Provider token and price constraints remain separate and unchanged, as do non-LLM quotes. No model median or per-customer observations are exposed through a new endpoint.

### Impact assessment

- Atomic PostgreSQL admission still checks the wallet and both caps across replicas. With 1 EUR available and a 0.70 EUR hold, only one such pending operation fits; this does not serialize every inference.
- The hold is a prediction, not a spending guarantee. An actual cost of 50 EUR is settled in full even against a 0.70 EUR hold, producing a technical negative balance and blocking new paid work. An unknown cost is never charged at the median or fallback. Numeric USD/EUR parity and top-up economics remain unchanged.
- Added service, command, scheduler registration and regression tests; changed only the LLM quote/replay path plus documentation and test support. No schema, migration, API, Go, UI, dependency, role, Stripe configuration or Envai BE change.
- The root Make cache refresh succeeded on the existing demo and published one aggregated model. Sanitized before/after wallet, ledger, top-up and reservation checksums match. Ten container IDs and Stripe CLI were preserved. The leader independently read back a valid shared database-cache entry, version 1, one model and future expiry; Stripe live mode remains false.

### Validation steps

- Parent ran 49 mapped billing/median/upstream test files through root Make against exclusive PostgreSQL 18 testing: 297 tests, 1999 assertions, no skips or warnings. Pint passes 1314 files. Delta Clover covers 110/123 executable lines (89.43%); every changed production file exceeds 80%, and the command is fully covered. No endpoint class changed.
- Real multiprocess PostgreSQL tests cover 100 admission attempts from two workers: one 0.70 EUR hold, 99 refusals and 0.30 EUR available. Two same-intent workers reuse one reservation. Tests also cover precise odd/even/outlier medians, zero, deduplication, unsupported/unknown observations, fallback, cache expiry/publication failure, caps, full settlement above/below the prediction and unknown-cost retention.
- The attempt to discover the entire repository suite stopped on an unrelated scenario-testing script not mounted by the pre-existing private runner. No mapped test was skipped or weakened; Go and UI checks were not rerun or claimed because their source and contracts did not change.
- Quality primary A terminated with a provider 502 before a verdict; sequential fallback B returned PASS. Focused security primary A returned PASS with a non-blocking cold-cache contention advisory. Both reviews refer to manifest 52069dd7ec0538e3819da72bd5d2c32d510b6027ae8cf167f7e0e9b3e6afd64d, with 17 code/test/doc files and eight private-helper deltas. Parent checked all hashes before documentation-only closure clarifications; executable sources stayed identical.
- The private runner preserves read-only dependencies. Its copied profile changes only private paths, PHPUnit cache to tmpfs and direct PCOV Clover generation without Collision's immutable-vendor reporter. Nine helper regressions pass; changed executable helper lines are covered. The original profile and proof artifacts remain intact.
- Parent stopped and disposed all envai-median-billing-20261101 test containers, networks and volumes. Ten persistent demo services remain healthy. No paid inference, payment, card, free credit, reset, commit or push was performed.
- Detailed ledger and evidence: [model-median reservation plan](../plans/2026-11-01-model-median-credit-reservations.md), private Clover and logs under /home/lorenzo/.cache/envai-median-billing-20261101/php/evidence/. Documentation closure is static-only, with executable tests and coverage N/A.

## Update 2026-11-01: payment UI text and hidden reserved credit

### Summary of changes

The company billing page now shows only available credit, without reserved or posted-credit secondary metrics. Redundant dialog descriptions and the Stripe Tax note are removed. The quote still clearly separates nominal credit from the server-provided total excluding VAT, and automatic-charge consent remains explicit with accessible collapsed terms.

### Technical reasoning

This is presentation only. Backend reservations, median estimates, API fields, available-credit calculation, tax computation, pricing, scope guards, consent versions, CSRF and trusted payment URLs are unchanged. The directive requires correct financial information, not a visible reserved-credit metric or tax-provider branding. No global visual theme or dependency changed.

### Impact assessment

- Eight files changed: three billing components, Italian billing messages, three unit-test files and the billing E2E spec. No backend, schema, route, auth, dependency, monetary callback or Stripe settings changed.
- Only the console container was replaced, using payment-ui-20261101, image 02eba0d766bfa0a05432c8efd0a4c1dbdee073f73d1a48f9f53425a9b54b7e11. Nine other services preserved their exact identities, images, mounts and ports. The canonical console overlay block was updated with backups; outside bytes and non-console structure are unchanged.
- During packaging, backend B mistakenly wrote into the old company-credit cache home. Its outputs were rejected and archived; C rebuilt the correct package from pre-task UI copies in the new home. One historical partial quality-v1 manifest was overwritten and no original byte copy was recoverable. This evidence loss is explicitly recorded, not silently restored or fabricated. Repository source, application data and the prior final financial quality-v2 evidence were unaffected.

### Validation steps

- Parent ran all six declared root console targets: lint, format, typecheck, 1470 unit tests, static build with 19 routes and 129 Playwright cases passed. No case deleted or skipped. The initial build failed on an ENOSPC source-guard write after compilation; the user freed space and the exact build command was rerun successfully.
- Istanbul covers the one added/modified executable statement (100%). A conservative full-file superset over the three changed components covers 143/165 statements (86.67%); all three exceed 80%. Private scripts pass 78 guard tests and 266/299 logical command lines (88.96%). Raw evidence is retained under /home/lorenzo/.cache/envai-payment-ui-20261101/evidence/.
- Actual Browser Use, not simulated browser claims: desktop 1440 and mobile 320 main page, 100 EUR quote to 105.50 EUR excluding VAT, and automatic-charge dialog; four PNGs read by the leader. No horizontal overflow or reserved/tax-brand text; full terms remain accessible. Diagnostics show one synthetic quote and zero real Stripe calls, paid charges/turns, top-ups, setup, autoricarica or outbound requests.
- Quality fallback B PASS on corrected manifest 370bcd180fcfe2098be0fe5dc02e562bab3f58c43f5032f61b02a28e9d95ad87. Primary DeepSeek reviewer was skipped due to the already-observed provider outage. Security review N/A for this frontend-only delta. Parent rechecked all eight source hashes after rollout.
- Parent confirmed new image, non-root user 65534:65534, read-only rootfs and healthy runtime. The live company billing HTML is byte-identical to the tested export. Source hash c9a3b8796ae74537f2de7ee2de00067d69177fed779fa5a45dae0ee824d2cac3, export hash 04bb9ba227074b83518cf993ad3114e27a6c69e369ae9c23c9ff5b42b7d8bec8. Ten services remain healthy; all temporary verification containers and both task previews were stopped, and the owned browser tab was closed. Required export and rollback images are retained.
- No real login, payment, provider call, wallet/database mutation, migration, seed, commit or push. Detailed dated checkpoints and the artifact-loss limitation remain in the [billing console simplification plan](../plans/2026-10-31-billing-console-simplification.md). Documentation closure uses static checks, executable tests and coverage N/A.

## Update 2026-11-01: billing CI formatting and Go lint

### Summary of changes

After publishing `84f1890` to the existing feature branch, the user authorized correcting the failed Console and Execution plane checks and pushing a follow-up. Six source and test files change: one Playwright formatting hunk, a dead private chat helper removed, a direct equivalent rates type conversion, a tagged switch in a test, two explicitly checked CloseScope errors and a regression for all four rate fields including invalid image rates.

### Technical reasoning

The live admission check remains in chat.go, before accepting a turn; the deleted helper has no callers. MaxPrice and ProviderRates contain the same four DecimalRate fields in the same order, so direct Go conversion preserves exact values and leaves all validation and provider serialization unchanged. The test-only changes strengthen error handling without weakening or removing assertions. No median, wallet, cap, currency, pricing, API, authorization, provider, dependency, workflow or production UI behavior changes.

The standard console-tooling volume set does not mount e2e, explaining why earlier local format checks could miss this file. The parent therefore ran the declared console targets with the existing console-e2e runner, which mounts the actual E2E sources, and pinned Prettier 3.9.10. No ignore rule or workflow was modified to obtain a pass.

### Impact assessment

- Baseline and quality cursor: `84f1890e57fc5214160db427031bf1c2a5cd21a6`. Untracked telemetry, the local coding-load-test binary and ignored scratch reproducers are preserved and remain outside publication.
- Scope is mechanical and low complexity, with no migration or architectural decision; no new plan is required. This entry extends the existing financial operation rather than creating a second feature record.
- A first backend proposal merely moved the rates struct literal into a helper and was rejected on inspection. The fallback replaces it with the actual direct conversion and adds coverage. No rejected helper remains.
- A minimal private PostgreSQL harness uses current read-only source, explicit non-root containers and a dedicated testing database, no host ports or real credentials. Its current Laravel migrations provision only that disposable database; historical data migrations are not new changes. No custom executable verification helper was introduced. Docker is used because the approved cached images and isolated volume are unavailable in Podman; no existing runtime was migrated.

### Validation steps

- Parent executed all six root console targets: formatting, lint, typecheck, 1470 unit tests, build with 19 routes and 129 Playwright cases pass. The formatter sees the real E2E file; the single formatting hunk changes no test semantics. Two unchanged ESLint warnings remain in filesystem.spec.ts and management.spec.ts.
- Parent ran root Make Go tests across all local packages with race detection and coverage, and go vet across all packages, both passing. Pinned golangci-lint 2.13.2 reports zero issues for every versioned Go package. The exact production delta is one executable statement in Rates, covered nine times; Rates is 100% covered. The overall Go report is 79.1%, an out-of-delta baseline metric, not the changed-line result. Test-source instrumentation and formatting-only frontend coverage are N/A; all affected tests ran.
- The real PostgreSQL usage suite passes, including TestPGUsageNoCallCompletionKeepsProofWithoutCostObservation with both newly checked errors, not skipped. Assertions still prove cancellation without cost, late actual-cost recording, scope closure and exclusion of the no-call proof from priced totals.
- Initial private test execution failed before any test ran because temporary binaries could not execute. The failure log is retained; only the private Go tmpfs was corrected to permit execution and all checks were rerun. A whole-worktree lint also found four unrelated problems exclusively in ignored tmp/coding-load-live-20261014 scratch programs. The parent independently verified that all versioned Go packages live in cmd and internal and linted both trees, matching a clean CI checkout; no source, test, exclusion or CI setting was changed to hide a versioned failure.
- Independent quality fallback B PASS and focused security primary A PASS. DeepSeek primary quality was skipped for the previously verified session outage. Six tested and reviewed file hashes match manifest `866b51c6223176b432707afa061dd25668fbdd484d42137d7e09d010886a55a7`; logs, coverage and manifest are private under /home/lorenzo/.cache/envai-billing-ci-20261101. The quality input initially requested exact authority paths; supplying the full named inputs resolved that clarification without changing code or requirements.
- Parent removed only the owned test containers, PostgreSQL volume and network via root Make, verified no task container remains and confirmed ten demo services healthy. No payment, provider call, application-data reset, migration on the demo, credential change or application deployment was performed. Fresh publication checks belong to the existing [draft pull request 53](https://github.com/digitalygo/envai-teams/pull/53); local results above are independent of the earlier failed run. Documentation closure is static-only, tests and coverage N/A.

## Update 2026-11-12: omit automatic provider output caps

### Summary of changes

The user explicitly requested removal of the billing-injected output cap and confirmed updating the [billing directive](../../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md). Go OpenRouter Chat, ChatStream and Decisions requests now omit automatic `max_tokens`, including the Decisions per-provider options map. No replacement token field, hidden default, per-agent setting or history truncation is introduced.

### Technical reasoning

A read-only diagnosis of the reported chat found a provider rejection when compaction sent 26,638 input tokens with a 235,929-token maximum output against a 262,144-token context window. The PHP quote used the catalog output maximum without subtracting the input, and Go copied it into the provider request. The user chose omission rather than a replacement ceiling. The shared clients cover orchestrator, subagents, compaction, title generation and managed wiki calls.

The change supersedes the earlier statement that provider token constraints remain unchanged, not the median-hold policy. The required internal reservation field `max_tokens`, its PHP calculation and validation, the Go decoder and the billing quote fixture remain intact for older peers. Current Go ignores the decoded value, including zero, negative or very large values, instead of using it to constrain or reject outbound requests. This compatibility choice avoids a coordinated PHP rollout or schema change; it does not claim that PHP admission stopped reading legacy catalog bounds.

### Impact assessment

- Production changes are limited to three Go files: `orchestrator/provider_usage.go`, `orchestrator/openrouter.go` and `decisions/openrouter.go`. Median or fallback reservations, atomic wallet/project/key admission, valid optional `max_price`, trusted provider routing, `require_parameters`, no-call release proof, actual settlement and unknown-outcome handling remain unchanged.
- Shared OpenAPI copies change descriptions only and remain byte-identical. Required fields, types, bounds and the internal fixture are unchanged. The directive, billing guide and wiki guide distinguish the legacy response field from provider-wire behavior.
- The provider's own defaults and hard limits still apply. Omission is not unlimited output or proof that every real provider request succeeds. The median hold remains an estimate, not a guaranteed maximum final charge.
- Baseline is `1a5dc285f4fb1c7caf9489e1f62b9a9f7c7d7482` on the previously approved feature branch. All ten pre-existing modified files, including the model-window test repair and ten-percent Compose threshold, remain byte-identical to the slice baseline. Untracked telemetry and the load-test binary are preserved.
- No PHP code, database, migration, grant, credential, public agent configuration or laboratory output-cap configuration changed. No application deployment, live provider call, failed-chat replay, payment, commit or push was performed. The running local gateway still uses its prior image and needs a separately applied rebuild to expose this source change.

### Validation steps

- Independently ran full Go tests with `-race -count=1`, scoped race coverage, `go vet ./...`, `go build ./...` and compile-only live-tagged suites through root Make in Podman with Go 1.26.10, read-only source/contracts/examples and networking disabled during execution: PASS.
- Regression cases capture the actual HTTP wire for Chat, ChatStream and Decisions with valid, absent and malformed price bounds and negative, zero, 235,929 and large legacy caps. They assert field absence rather than zero, preserve exact messages and tools, and retain denial, no-call release, release failure, missing-proof and actual-settlement checks. A large compaction test verifies full input, one compaction plus one parent request, and both settlements without an output cap.
- Existing cap assertions were adapted to the approved behavior; unrelated financial assertions were retained. No test was deleted or disabled to make the suite pass. The ENV101 real-database cross-plane scenario was compiled but not executed; PHP runtime and live provider behavior are not claimed from these tests.
- The one modified executable production line is covered; all three statements in intersecting Go coverage blocks are covered, 100%. Both spend-bound functions retain 100% function coverage. Other production changes remove wire fields or code. Documentation and description-only schema edits have coverage N/A.
- Parsed OpenAPI is semantically identical to HEAD after excluding descriptions; both copies match byte-for-byte. Markdown lint with MD013 disabled and whitespace checks pass. Three pre-existing billing-guide links to moved console pages remain out-of-scope signals; no new broken link was introduced.
- Independent quality and focused security reviews return PASS on the 15-file manifest `7233163ad677f03d9adb006c7d8661a965e9f0ea7885158dd4799f67a50a4c04`, rechecked without drift. Evidence is retained under `/tmp/envai-remove-output-cap-verify-BBeUfE/`, especially `logs/leader-verification.log`, `out/leader.cover`, `leader-manifest.json` and `leader-delta-coverage.json`.
- Removed the task's Podman tooling image and both cache volumes; no task containers remain. Frozen source and diagnostic artifacts are retained. The requested Docker demo gateway `228881346cf4` remains running and healthy without any lifecycle change from this slice.

### Follow-up: authorized local gateway update

The user subsequently requested updating the gateway. A new private profile in `~/.cache/envai-gateway-output-cap-20261112/` builds only the gateway from a clean tracked export plus the three reviewed production Go files. The leader independently compared all 228 non-test files with the reviewed working tree. The revision label identifies baseline `1a5dc28` plus output-cap manifest `7233163a`, rather than claiming the uncommitted fix is a pure Git commit.

The final overlay changes only the image on the previous complete private runtime profile. The compaction threshold remains `0.1`; PHP, its Apache hotfix, the databases, billing settings, credentials, mounts, ports, networks and security controls are preserved. The independent cached build regenerated the BuildKit attestation/index identity, so the candidate pin was refreshed and reverified before review; the superseded candidate was never deployed. The final pin is `sha256:0491b5867bf0174cd7aa766b3ea06712221120913e2f51f9e1ca5e960cce4e93`.

Fresh operational quality and security reviews passed the three private static files, with the previous source gate unchanged. Preflight required unchanged source/profile hashes, exact target and eleven non-target identities, full effective-environment equality checked only in memory, unchanged isolation and resources, and zero running turns and in-flight invocations in a read-only transaction. The first apply delegation stopped before lifecycle because it compared an unset Compose entrypoint to the live inherited entrypoint. The parent independently confirmed the candidate image's entrypoint, command, user and working directory match the live values; the fallback completed the corrected effective-configuration check without changing any source or runtime configuration.

The authorized root Make `output-cap-apply` target then ran once with `up -d --no-deps --no-build --pull never --force-recreate --wait --wait-timeout 180 gateway`, exit 0. Container `2ccb63980be524cbc37cce697207dca19ca17d4aa438bb8a4d2b2d24c1b7702b` now runs the final pinned image. Independent parent postflight confirms Docker healthy, direct HTTP health 200, threshold `0.1`, matching effective environment and image defaults, unchanged hardening/resources, and exact continuity of all eleven non-target services. The former gateway image `2c50eb4a` remains available; old private aliases and profiles are not rewritten, so the new task-specific profile is the reproducible gateway update path.

No migration, grant, seeder, reset, credential change, PHP recreation, automatic rollback, paid provider call, failed-chat replay, commit or push occurred. Health checks and verified image provenance prove deployment of the reviewed code, not successful paid inference with provider defaults. The gateway is intentionally left running for the user. No temporary build-project container remains.

Operational evidence: `/tmp/envai-output-cap-leader-build.log`, `/tmp/envai-output-cap-deployment-manifest.json`, `/tmp/envai-output-cap-final-preflight.json`, `/tmp/envai-output-cap-pre-apply.json`, `/tmp/envai-output-cap-apply-result.json` and `/tmp/envai-output-cap-leader-postflight.json`. The one-shot fallback command launcher is retained at `/tmp/envai-output-cap-apply-fallback.py`; it is not an installed reusable operator. This follow-up changes an image pin and operational state, not executable repository code; additional code coverage is N/A, with the prior source tests and fresh build/configuration/lifecycle checks as evidence.

## Update 2026-11-13: repair PR 58 test failures

### Summary of changes

The user approved fixing the two failing checks on [pull request 58](https://github.com/digitalygo/envai-teams/pull/58), based on `e2373c4`. The delta contains only three test files: the ENV101 seeder fixture and two Go orchestrator test files. The Go changes use an equivalent promoted method selector and equivalent Boolean expressions to satisfy the three staticcheck findings.

### Technical reasoning

The successful ENV101 fixture test changed Laravel configuration to host `pgsql`, but `RefreshDatabase` had already opened a connection whose cached host remained `127.0.0.1` on CI. The production seeder correctly rejected that inconsistent metadata. The test now temporarily aligns only the cached host through a test-local helper, after checking both the connection database and the real SQL `current_database()` are `testing`. Exact metadata restoration runs in `finally`, without replacing the connection, PDO, or active transaction. Both canonical and loopback cases run, including callback failure restoration and rejection of a mismatched cached host before fixture writes.

### Impact assessment

The production seeder, its exact database/host/URL/cache guards, all production code, migrations, CI workflows, runner routing, and financial rules are unchanged. Existing assertions and cases remain; none were skipped or weakened. The demo gateway and unrelated preview container were not restarted. Publication updates the existing feature branch and PR only, not an automatic merge or deployment.

### Validation steps

- Independent root Make checks passed: 15 Pest cases with 1,364 assertions, scoped Pint, the full Go suite with `-race -count=1`, `go vet ./...`, `go build ./...`, and golangci-lint 2.13.2 with zero issues. The checked source copies match the three-file manifest. Coverage of production delta is N/A because no executable production line changed; the added test cases were executed.
- Before the accepted Pest run, the parent independently verified the private Podman project, internal network, no published ports, PHP 8.5.12, PostgreSQL 18.6, physical loopback connection to the disposable `testing` database, absent URL/config-cache overrides, and absence of application `.env`. Go verification ran without networking. The real cross-plane Go ENV101 suite was not run, and the full PHP suite is delegated to the subsequent GitHub CI run.
- An earlier developer baseline test ran after a shell-quoting preflight error in a newly created isolated Docker database. That ordering error was rejected as verification evidence. A later Podman attempt stopped before Pest because the imported PHP binary carried a bind-port file capability. A CLI-only temporary image removed that unnecessary file capability, preserving all-capability drop, no-new-privileges, and read-only rootfs. Fresh ordered verification and the parent's independent repeat both passed; no application database was involved.
- Independent quality and focused security reviews passed the unchanged three-file snapshot. Evidence: `/tmp/envai-pr58-leader-php.log`, `/tmp/envai-pr58-leader-go.log`, and `/tmp/envai-pr58-zvW8bNjU/manifest.txt`.
- Removed the task's containers, internal network, derived PHP CLI image, and three imported test-image tags. A targeted second cleanup completed after an initial aardvark teardown error, without changing global runtime configuration. No task service remains running; frozen source and logs are retained. Pre-existing telemetry and the load-test binary remain excluded.
- GitHub CI results after publication remain separate from the local checks above and are recorded on the PR. No CI success is inferred from local verification.

### Follow-up: restore PHP test discovery

Both PHP jobs in [run 43400093685](https://github.com/digitalygo/envai-teams/actions/runs/43400093685) at `7f4085d` stop on an unclosed test callback in `IndexModelActionTest.php`. The repair adds only the missing `});` and a separating blank line before the selectable-model test, preserving all 13 sibling cases and every assertion. No application behavior, CI configuration, migration, or contract changes.

The leader independently ran syntax checking, all 50 focused endpoint and upstream model tests with 225 assertions, and full-tree Pint over 1,337 files through root Make. All passed with PHP 8.5.12, PostgreSQL 18.7, and 173 lock-exact packages in an isolated Podman project. The fixed test hash is `debc8b71744363a004888f880749795f187d371f16f4e599d872deced3980d64`. Coverage is N/A because the delimiter adds no executable lines. Independent quality review returned PASS; security review is N/A for this test-delimiter-only delta.

An initial copied vendor was stale and its results were rejected. The fallback supplied lock-exact dependencies. Its full-suite attempt reported 4,652 passes, 51 failures and 13 existing skips, with missing Redis, missing deployment-file mounts and fixture/order-dependent failures outside this repair. These are local verification limitations, not evidence of a passing full CI suite. No test was skipped or weakened by the repair, and no commit, push or deployment was performed. The private harness under `/tmp/envai-pr58-task-8eYkXI5E` remained temporarily available for the user's subsequent compaction and OCR corrections. At final closure its containers, network, dependency volume and task image tags were removed; logs and frozen source remain. The final cumulative check passed 108 PHP tests with 688 assertions and Pint over 1,339 files. The follow-up results are recorded in the [compaction operation](2026-08-24-chat-execution-model.md) and [OCR operation](2026-10-24-console-team-test-chat.md), without claiming a full PHP CI pass or publication.
