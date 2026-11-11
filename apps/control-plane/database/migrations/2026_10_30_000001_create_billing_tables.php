<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('billing_wallets', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('company_id', 30)->unique();
            $table->string('currency', 3)->default('EUR');
            $table->decimal('balance_amount', 30, 12)->default(0);
            $table->decimal('reserved_amount', 30, 12)->default(0);
            $table->unsignedBigInteger('revision')->default(1);
            $table->string('stripe_customer_id')->nullable();
            $table->string('stripe_payment_method_id')->nullable();
            $table->timestampTz('payment_method_configured_at')->nullable();
            $table->timestampsTz();

            $table->foreign('company_id')
                ->references('id')
                ->on('companies')
                ->restrictOnDelete();
        });

        Schema::create('billing_spend_limits', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('company_id', 30);
            $table->string('project_id', 30);
            $table->string('api_key_id', 30)->nullable();
            $table->decimal('amount', 30, 12)->nullable();
            $table->string('reset_unit', 10)->nullable();
            $table->unsignedInteger('reset_every')->nullable();
            $table->timestampTz('reset_anchor_at')->nullable();
            $table->string('reset_timezone', 64)->nullable();
            $table->timestampTz('activated_at')->nullable();
            $table->timestampTz('deactivated_at')->nullable();
            $table->unsignedBigInteger('revision')->default(1);
            $table->string('created_by_user_id', 30)->nullable();
            $table->string('updated_by_user_id', 30)->nullable();
            $table->timestampsTz();

            $table->index(['company_id', 'project_id']);
            $table->index(['project_id', 'api_key_id']);
            $table->foreign('company_id')
                ->references('id')
                ->on('companies')
                ->restrictOnDelete();
            $table->foreign('project_id')
                ->references('id')
                ->on('projects')
                ->restrictOnDelete();
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
            $table->foreign('created_by_user_id')
                ->references('id')
                ->on('users')
                ->nullOnDelete();
            $table->foreign('updated_by_user_id')
                ->references('id')
                ->on('users')
                ->nullOnDelete();
        });

        Schema::create('billing_spend_periods', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('spend_limit_id', 40);
            $table->string('project_id', 30);
            $table->string('api_key_id', 30)->nullable();
            $table->string('currency', 3)->default('EUR');
            $table->timestampTz('starts_at');
            $table->timestampTz('ends_at')->nullable();
            $table->decimal('spent_amount', 30, 12)->default(0);
            $table->decimal('reserved_amount', 30, 12)->default(0);
            $table->unsignedBigInteger('reset_version')->default(1);
            $table->timestampsTz();

            $table->unique(['spend_limit_id', 'starts_at']);
            $table->index(['spend_limit_id', 'ends_at']);
            $table->index(['project_id', 'starts_at']);
            $table->foreign('spend_limit_id')
                ->references('id')
                ->on('billing_spend_limits')
                ->restrictOnDelete();
            $table->foreign('project_id')
                ->references('id')
                ->on('projects')
                ->restrictOnDelete();
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
        });

        Schema::create('billing_reservations', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('company_id', 30);
            $table->string('project_id', 30);
            $table->string('api_key_id', 30);
            $table->string('workspace_id', 30)->nullable();
            $table->string('chat_id', 30)->nullable();
            $table->string('turn_id', 80)->nullable();
            $table->string('origin_type', 40);
            $table->string('origin_id', 80);
            $table->string('source_kind', 40);
            $table->string('source_id', 80);
            $table->string('invocation_id', 40)->nullable();
            $table->string('image_generation_request_id', 30)->nullable();
            $table->string('owner_token', 80)->nullable();
            $table->string('claim_token', 80)->nullable();
            $table->unsignedBigInteger('fence')->nullable();
            $table->string('project_period_id', 40)->nullable();
            $table->string('api_key_period_id', 40)->nullable();
            $table->string('currency', 3)->default('EUR');
            $table->decimal('max_amount', 30, 12);
            $table->decimal('settled_amount', 30, 12)->nullable();
            $table->decimal('source_amount', 30, 12)->nullable();
            $table->string('source_currency', 3)->nullable();
            $table->string('status', 20)->default('held');
            $table->string('settlement_source_id', 40)->nullable();
            $table->string('settlement_key')->nullable();
            $table->string('media_aggregate_state', 20)->nullable();
            $table->decimal('media_aggregated_amount', 30, 12)->default(0);
            $table->date('media_admission_day')->nullable();
            $table->string('media_category', 40)->nullable();
            $table->string('idempotency_key');
            $table->timestampTz('held_at');
            $table->timestampTz('settled_at')->nullable();
            $table->timestampTz('unknown_at')->nullable();
            $table->timestampTz('released_at')->nullable();
            $table->string('release_reason')->nullable();
            $table->timestampsTz();

            $table->unique(['source_kind', 'source_id']);
            $table->unique(['company_id', 'idempotency_key']);
            $table->index(['company_id', 'status']);
            $table->index(['project_id', 'status']);
            $table->index(['api_key_id', 'status']);
            $table->index('image_generation_request_id');
            $table->index('invocation_id');
            $table->index('media_admission_day');
            $table->foreign('company_id')
                ->references('id')
                ->on('companies')
                ->restrictOnDelete();
            $table->foreign('project_id')
                ->references('id')
                ->on('projects')
                ->restrictOnDelete();
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
            $table->foreign('invocation_id')
                ->references('id')
                ->on('ai_invocations')
                ->restrictOnDelete();
            $table->foreign('image_generation_request_id')
                ->references('id')
                ->on('image_generation_requests')
                ->cascadeOnDelete();
            $table->foreign('project_period_id')
                ->references('id')
                ->on('billing_spend_periods')
                ->restrictOnDelete();
            $table->foreign('api_key_period_id')
                ->references('id')
                ->on('billing_spend_periods')
                ->restrictOnDelete();
        });

        Schema::create('billing_auto_recharge_settings', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('company_id', 30)->unique();
            $table->boolean('enabled')->default(false);
            $table->decimal('amount', 30, 12)->default(10);
            $table->decimal('threshold', 30, 12)->default(5);
            $table->string('state', 20)->default('disabled');
            $table->boolean('armed')->default(false);
            $table->string('episode_id', 40)->nullable();
            $table->timestampTz('episode_opened_at')->nullable();
            $table->timestampTz('episode_closed_at')->nullable();
            $table->timestampTz('armed_at')->nullable();
            $table->unsignedBigInteger('config_version')->default(1);
            $table->string('consent_version')->nullable();
            $table->timestampTz('consent_at')->nullable();
            $table->string('stripe_payment_method_id')->nullable();
            $table->string('updated_by_user_id', 30)->nullable();
            $table->timestampsTz();

            $table->foreign('company_id')
                ->references('id')
                ->on('companies')
                ->restrictOnDelete();
            $table->foreign('updated_by_user_id')
                ->references('id')
                ->on('users')
                ->nullOnDelete();
        });

        Schema::create('billing_topups', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('company_id', 30);
            $table->string('created_by_user_id', 30)->nullable();
            $table->string('auto_recharge_setting_id', 40)->nullable();
            $table->string('currency', 3)->default('EUR');
            $table->decimal('credit_amount', 30, 12);
            $table->decimal('fee_amount', 30, 12);
            $table->decimal('subtotal_amount', 30, 12);
            $table->decimal('tax_amount', 30, 12)->nullable();
            $table->decimal('total_amount', 30, 12)->nullable();
            $table->unsignedBigInteger('credit_minor');
            $table->unsignedBigInteger('fee_minor');
            $table->unsignedBigInteger('subtotal_minor');
            $table->unsignedBigInteger('tax_minor')->nullable();
            $table->unsignedBigInteger('total_minor')->nullable();
            $table->unsignedInteger('fee_bps')->default(550);
            $table->string('fee_policy_version');
            $table->string('tax_policy_version')->nullable();
            $table->string('tax_status')->nullable();
            $table->string('status', 20)->default('pending');
            $table->string('funding_source', 20)->default('manual');
            $table->string('stripe_checkout_session_id')->nullable();
            $table->string('stripe_payment_intent_id')->nullable();
            $table->string('stripe_customer_id')->nullable();
            $table->boolean('stripe_livemode')->nullable();
            $table->string('consent_version')->nullable();
            $table->string('idempotency_key');
            $table->timestampTz('credited_at')->nullable();
            $table->timestampTz('reversed_at')->nullable();
            $table->string('reversal_reason')->nullable();
            $table->timestampsTz();

            $table->unique(['company_id', 'idempotency_key']);
            $table->index(['company_id', 'status', 'created_at']);
            $table->foreign('company_id')
                ->references('id')
                ->on('companies')
                ->restrictOnDelete();
            $table->foreign('created_by_user_id')
                ->references('id')
                ->on('users')
                ->nullOnDelete();
            $table->foreign('auto_recharge_setting_id')
                ->references('id')
                ->on('billing_auto_recharge_settings')
                ->nullOnDelete();
        });

        Schema::create('billing_webhook_receipts', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('event_id')->unique();
            $table->string('event_type');
            $table->string('object_id')->nullable();
            $table->string('payload_hash', 64);
            $table->string('state', 20)->default('received');
            $table->string('company_id', 30)->nullable();
            $table->string('topup_id', 40)->nullable();
            $table->boolean('livemode')->nullable();
            $table->unsignedInteger('attempts')->default(0);
            $table->string('last_error_code')->nullable();
            $table->timestampTz('received_at');
            $table->timestampTz('processed_at')->nullable();
            $table->timestampsTz();

            $table->index(['state', 'received_at']);
            $table->index('company_id');
            $table->foreign('company_id')
                ->references('id')
                ->on('companies')
                ->restrictOnDelete();
            $table->foreign('topup_id')
                ->references('id')
                ->on('billing_topups')
                ->nullOnDelete();
        });

        Schema::create('billing_notices', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('dedupe_key')->unique();
            $table->string('company_id', 30);
            $table->string('project_id', 30)->nullable();
            $table->string('api_key_id', 30)->nullable();
            $table->string('chat_id', 30)->nullable();
            $table->string('turn_id', 80)->nullable();
            $table->string('type', 40);
            $table->string('reason', 80);
            $table->string('scope', 20);
            $table->jsonb('public_data')->default('{}');
            $table->string('status', 20)->default('pending');
            $table->unsignedBigInteger('wallet_revision')->default(0);
            $table->timestampTz('dispatched_at')->nullable();
            $table->string('last_error_code')->nullable();
            $table->timestampsTz();

            $table->index(['company_id', 'status', 'created_at']);
            $table->index(['project_id', 'created_at']);
            $table->index('api_key_id');
            $table->foreign('company_id')
                ->references('id')
                ->on('companies')
                ->restrictOnDelete();
            $table->foreign('project_id')
                ->references('id')
                ->on('projects')
                ->restrictOnDelete();
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
        });

        Schema::create('billing_media_aggregates', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('company_id', 30);
            $table->string('project_id', 30);
            $table->string('api_key_id', 30);
            $table->date('admission_day');
            $table->string('currency', 3)->default('EUR');
            $table->string('cost_category', 40);
            $table->decimal('priced_total', 30, 12)->default(0);
            $table->decimal('held_total', 30, 12)->default(0);
            $table->unsignedBigInteger('priced_observations')->default(0);
            $table->unsignedBigInteger('unknown_observations')->default(0);
            $table->unsignedBigInteger('held_observations')->default(0);
            $table->timestampsTz();

            $table->unique(
                ['company_id', 'project_id', 'api_key_id', 'admission_day', 'currency', 'cost_category'],
                'billing_media_aggregates_scope_unique',
            );
            $table->index(['company_id', 'admission_day']);
            $table->index(['project_id', 'admission_day']);
            $table->foreign('company_id')
                ->references('id')
                ->on('companies')
                ->restrictOnDelete();
            $table->foreign('project_id')
                ->references('id')
                ->on('projects')
                ->restrictOnDelete();
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
        });

        Schema::create('billing_transactions', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('company_id', 30);
            $table->string('wallet_id', 40);
            $table->string('project_id', 30)->nullable();
            $table->string('api_key_id', 30)->nullable();
            $table->string('reservation_id', 40)->nullable();
            $table->string('billing_topup_id', 40)->nullable();
            $table->string('usage_cost_observation_id', 40)->nullable();
            $table->string('kind', 40);
            $table->string('currency', 3)->default('EUR');
            $table->decimal('amount', 30, 12);
            $table->decimal('source_amount', 30, 12)->nullable();
            $table->string('source_currency', 3)->nullable();
            $table->string('source_kind', 40)->nullable();
            $table->string('source_id', 80)->nullable();
            $table->string('idempotency_key');
            $table->unsignedBigInteger('wallet_revision');
            $table->timestampTz('occurred_at');
            $table->timestampsTz();

            $table->unique(['company_id', 'idempotency_key']);
            $table->index(['company_id', 'occurred_at', 'id']);
            $table->index(['project_id', 'occurred_at']);
            $table->index('wallet_id');
            $table->foreign('company_id')
                ->references('id')
                ->on('companies')
                ->restrictOnDelete();
            $table->foreign('wallet_id')
                ->references('id')
                ->on('billing_wallets')
                ->restrictOnDelete();
            $table->foreign('project_id')
                ->references('id')
                ->on('projects')
                ->restrictOnDelete();
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
            $table->foreign('reservation_id')
                ->references('id')
                ->on('billing_reservations')
                ->nullOnDelete();
            $table->foreign('billing_topup_id')
                ->references('id')
                ->on('billing_topups')
                ->restrictOnDelete();
            $table->foreign('usage_cost_observation_id')
                ->references('id')
                ->on('usage_cost_observations')
                ->nullOnDelete();
        });

        if (DB::getDriverName() === 'pgsql') {
            $this->createConstraints();
        }

        DB::statement('CREATE UNIQUE INDEX billing_spend_limits_project_unique ON billing_spend_limits (project_id) WHERE api_key_id IS NULL');
        DB::statement('CREATE UNIQUE INDEX billing_spend_limits_key_unique ON billing_spend_limits (project_id, api_key_id) WHERE api_key_id IS NOT NULL');
        DB::statement('CREATE UNIQUE INDEX billing_topups_payment_intent_unique ON billing_topups (stripe_payment_intent_id) WHERE stripe_payment_intent_id IS NOT NULL');
        DB::statement('CREATE UNIQUE INDEX billing_topups_checkout_session_unique ON billing_topups (stripe_checkout_session_id) WHERE stripe_checkout_session_id IS NOT NULL');
        DB::statement("CREATE UNIQUE INDEX billing_topups_one_in_flight_automatic_unique ON billing_topups (company_id) WHERE funding_source = 'automatic' AND status IN ('queued','submitting','pending','requires_action','processing','unknown')");
        DB::statement('CREATE UNIQUE INDEX billing_transactions_observation_unique ON billing_transactions (usage_cost_observation_id) WHERE usage_cost_observation_id IS NOT NULL');
    }

    public function down(): void
    {
        if (DB::getDriverName() === 'pgsql') {
            foreach ([
                'billing_wallets',
                'billing_spend_limits',
                'billing_reservations',
                'billing_topups',
                'billing_auto_recharge_settings',
                'billing_notices',
                'billing_media_aggregates',
            ] as $table) {
                DB::unprepared('DROP TRIGGER IF EXISTS '.$table.'_company_immutable ON '.$table);
            }

            DB::unprepared('DROP FUNCTION IF EXISTS billing_company_immutable()');
            DB::unprepared('DROP TRIGGER IF EXISTS billing_transactions_append_only ON billing_transactions');
            DB::unprepared('DROP FUNCTION IF EXISTS billing_transactions_append_only()');
        }

        Schema::dropIfExists('billing_transactions');
        Schema::dropIfExists('billing_media_aggregates');
        Schema::dropIfExists('billing_notices');
        Schema::dropIfExists('billing_webhook_receipts');
        Schema::dropIfExists('billing_topups');
        Schema::dropIfExists('billing_auto_recharge_settings');
        Schema::dropIfExists('billing_reservations');
        Schema::dropIfExists('billing_spend_periods');
        Schema::dropIfExists('billing_spend_limits');
        Schema::dropIfExists('billing_wallets');
    }

    private function createConstraints(): void
    {
        DB::statement("ALTER TABLE billing_wallets ADD CONSTRAINT billing_wallets_amounts_check CHECK (currency = 'EUR' AND reserved_amount >= 0 AND revision >= 1)");
        DB::statement('ALTER TABLE billing_spend_limits ADD CONSTRAINT billing_spend_limits_amount_check CHECK (amount IS NULL OR amount >= 0)');
        DB::statement("ALTER TABLE billing_spend_limits ADD CONSTRAINT billing_spend_limits_reset_check CHECK ((reset_unit IS NULL AND reset_every IS NULL AND reset_anchor_at IS NULL AND reset_timezone IS NULL) OR (reset_unit IN ('hour','day','week','month') AND reset_every >= 1 AND reset_anchor_at IS NOT NULL AND reset_timezone IS NOT NULL))");
        DB::statement('ALTER TABLE billing_spend_limits ADD CONSTRAINT billing_spend_limits_active_check CHECK ((amount IS NULL AND activated_at IS NULL) OR (amount IS NOT NULL AND activated_at IS NOT NULL))');
        DB::statement('ALTER TABLE billing_spend_limits ADD CONSTRAINT billing_spend_limits_reset_requires_amount_check CHECK (amount IS NOT NULL OR reset_unit IS NULL)');
        DB::statement("ALTER TABLE billing_spend_periods ADD CONSTRAINT billing_spend_periods_amounts_check CHECK (currency = 'EUR' AND spent_amount >= 0 AND reserved_amount >= 0 AND reset_version >= 1 AND (ends_at IS NULL OR ends_at > starts_at))");
        DB::statement("ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservations_source_check CHECK ((source_kind = 'ai_invocation' AND invocation_id IS NOT NULL AND image_generation_request_id IS NULL) OR (source_kind = 'media_generation' AND image_generation_request_id IS NOT NULL AND invocation_id IS NULL))");
        DB::statement("ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservations_amounts_check CHECK (currency = 'EUR' AND max_amount > 0 AND (settled_amount IS NULL OR settled_amount >= 0) AND (source_amount IS NULL OR source_amount >= 0) AND media_aggregated_amount >= 0)");
        DB::statement("ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservations_status_check CHECK (status IN ('held','settled','unknown','released'))");
        DB::statement("ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservations_settlement_check CHECK ((status = 'settled' AND settled_amount IS NOT NULL AND settled_at IS NOT NULL) OR (status <> 'settled' AND settled_amount IS NULL) OR (status = 'unknown' AND settled_amount IS NULL AND unknown_at IS NOT NULL))");
        DB::statement("ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservations_media_state_check CHECK (media_aggregate_state IS NULL OR media_aggregate_state IN ('priced','unknown'))");
        DB::statement('ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservations_fence_check CHECK (fence IS NULL OR fence >= 1)');
        DB::statement("ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservations_source_currency_check CHECK (source_currency IS NULL OR source_currency ~ '^[A-Z]{3}$')");
        DB::statement("ALTER TABLE billing_topups ADD CONSTRAINT billing_topups_amounts_check CHECK (currency = 'EUR' AND credit_amount > 0 AND fee_amount >= 0 AND subtotal_amount = credit_amount + fee_amount AND (tax_amount IS NULL OR tax_amount >= 0) AND (total_amount IS NULL OR (tax_amount IS NOT NULL AND total_amount = subtotal_amount + tax_amount)) AND credit_minor > 0 AND fee_minor >= 0 AND subtotal_minor = credit_minor + fee_minor AND (tax_minor IS NULL OR tax_minor >= 0) AND (total_minor IS NULL OR (tax_minor IS NOT NULL AND total_minor = subtotal_minor + tax_minor)) AND credit_amount = credit_minor::numeric / 100 AND fee_amount = fee_minor::numeric / 100 AND subtotal_amount = subtotal_minor::numeric / 100 AND (tax_amount IS NULL OR tax_amount = tax_minor::numeric / 100) AND (total_amount IS NULL OR total_amount = total_minor::numeric / 100))");
        DB::statement('ALTER TABLE billing_topups ADD CONSTRAINT billing_topups_fee_check CHECK (fee_bps >= 0 AND fee_bps <= 10000)');
        DB::statement("ALTER TABLE billing_topups ADD CONSTRAINT billing_topups_status_check CHECK (status IN ('queued','submitting','pending','requires_action','processing','paid','failed','expired','cancelled','unknown','reversed') AND funding_source IN ('manual','automatic') AND (credited_at IS NULL OR status IN ('paid','reversed')) AND (reversed_at IS NULL OR status = 'reversed') AND (funding_source = 'automatic' OR status NOT IN ('queued','submitting')))");
        DB::statement("ALTER TABLE billing_topups ADD CONSTRAINT billing_topups_stripe_object_check CHECK (status NOT IN ('processing','paid','reversed') OR stripe_checkout_session_id IS NOT NULL OR stripe_payment_intent_id IS NOT NULL)");
        DB::statement('ALTER TABLE billing_auto_recharge_settings ADD CONSTRAINT billing_auto_recharge_amounts_check CHECK (amount >= 10 AND threshold >= 5 AND config_version >= 1)');
        DB::statement("ALTER TABLE billing_auto_recharge_settings ADD CONSTRAINT billing_auto_recharge_state_check CHECK (state IN ('disabled','idle','armed','submitting','pending','unknown') AND (enabled = false AND state = 'disabled' OR enabled = true) AND (enabled = false OR consent_version IS NOT NULL))");
        DB::statement("ALTER TABLE billing_webhook_receipts ADD CONSTRAINT billing_webhook_receipts_check CHECK (state IN ('received','processing','processed','ignored','failed') AND length(payload_hash) = 64 AND attempts >= 0)");
        DB::statement("ALTER TABLE billing_notices ADD CONSTRAINT billing_notices_check CHECK (type IN ('billing.limit_reached','billing.credit_exhausted') AND scope IN ('company','project','api_key') AND status IN ('pending','dispatched','failed') AND (status = 'dispatched' OR dispatched_at IS NULL) AND (status <> 'dispatched' OR dispatched_at IS NOT NULL))");
        DB::statement("ALTER TABLE billing_media_aggregates ADD CONSTRAINT billing_media_aggregates_check CHECK (currency = 'EUR' AND priced_total >= 0 AND held_total >= 0 AND priced_observations >= 0 AND unknown_observations >= 0 AND held_observations >= 0)");
        DB::statement("ALTER TABLE billing_transactions ADD CONSTRAINT billing_transactions_kind_check CHECK (kind IN ('consumption','consumption_adjustment','topup_credit','topup_reversal','adjustment') AND currency = 'EUR' AND wallet_revision >= 1 AND (source_amount IS NULL OR source_amount >= 0) AND (source_currency IS NULL OR source_currency ~ '^[A-Z]{3}$'))");
        DB::unprepared(<<<'SQL'
            CREATE OR REPLACE FUNCTION billing_company_immutable() RETURNS trigger AS $$
            BEGIN
                IF NEW.company_id IS DISTINCT FROM OLD.company_id THEN
                    RAISE EXCEPTION 'billing company is immutable' USING ERRCODE = 'restrict_violation';
                END IF;

                RETURN NEW;
            END;
            $$ LANGUAGE plpgsql;

            DROP TRIGGER IF EXISTS billing_wallets_company_immutable ON billing_wallets;
            CREATE TRIGGER billing_wallets_company_immutable BEFORE UPDATE OF company_id ON billing_wallets FOR EACH ROW EXECUTE FUNCTION billing_company_immutable();

            DROP TRIGGER IF EXISTS billing_spend_limits_company_immutable ON billing_spend_limits;
            CREATE TRIGGER billing_spend_limits_company_immutable BEFORE UPDATE OF company_id ON billing_spend_limits FOR EACH ROW EXECUTE FUNCTION billing_company_immutable();

            DROP TRIGGER IF EXISTS billing_reservations_company_immutable ON billing_reservations;
            CREATE TRIGGER billing_reservations_company_immutable BEFORE UPDATE OF company_id ON billing_reservations FOR EACH ROW EXECUTE FUNCTION billing_company_immutable();

            DROP TRIGGER IF EXISTS billing_topups_company_immutable ON billing_topups;
            CREATE TRIGGER billing_topups_company_immutable BEFORE UPDATE OF company_id ON billing_topups FOR EACH ROW EXECUTE FUNCTION billing_company_immutable();

            DROP TRIGGER IF EXISTS billing_auto_recharge_settings_company_immutable ON billing_auto_recharge_settings;
            CREATE TRIGGER billing_auto_recharge_settings_company_immutable BEFORE UPDATE OF company_id ON billing_auto_recharge_settings FOR EACH ROW EXECUTE FUNCTION billing_company_immutable();

            DROP TRIGGER IF EXISTS billing_notices_company_immutable ON billing_notices;
            CREATE TRIGGER billing_notices_company_immutable BEFORE UPDATE OF company_id ON billing_notices FOR EACH ROW EXECUTE FUNCTION billing_company_immutable();

            DROP TRIGGER IF EXISTS billing_media_aggregates_company_immutable ON billing_media_aggregates;
            CREATE TRIGGER billing_media_aggregates_company_immutable BEFORE UPDATE OF company_id ON billing_media_aggregates FOR EACH ROW EXECUTE FUNCTION billing_company_immutable();
            SQL);

        DB::unprepared(<<<'SQL'
            CREATE OR REPLACE FUNCTION billing_transactions_append_only() RETURNS trigger AS $$
            BEGIN
                RAISE EXCEPTION 'billing transactions are append only' USING ERRCODE = 'restrict_violation';
            END;
            $$ LANGUAGE plpgsql;

            DROP TRIGGER IF EXISTS billing_transactions_append_only ON billing_transactions;

            CREATE TRIGGER billing_transactions_append_only
                BEFORE UPDATE OR DELETE ON billing_transactions
                FOR EACH ROW
                EXECUTE FUNCTION billing_transactions_append_only();
            SQL);
    }
};
