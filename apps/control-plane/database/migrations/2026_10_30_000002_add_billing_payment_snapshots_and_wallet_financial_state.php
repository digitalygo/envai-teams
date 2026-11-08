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
        Schema::table('billing_wallets', function (Blueprint $table): void {
            $table->string('financial_state', 30)->default('normal');
            $table->string('financial_review_reason', 80)->nullable();
        });

        Schema::table('billing_topups', function (Blueprint $table): void {
            $table->unsignedBigInteger('auto_recharge_config_version')->nullable();
            $table->string('auto_recharge_episode_id', 40)->nullable();
            $table->decimal('auto_recharge_threshold', 30, 12)->nullable();
            $table->string('tax_calculation_ref')->nullable();
            $table->timestampTz('submission_started_at')->nullable();
        });

        if (DB::getDriverName() === 'pgsql') {
            $this->createConstraints();
        }
    }

    public function down(): void
    {
        if (DB::getDriverName() === 'pgsql') {
            DB::unprepared('DROP TRIGGER IF EXISTS billing_topups_payment_snapshot_immutable ON billing_topups');
            DB::unprepared('DROP FUNCTION IF EXISTS billing_topups_payment_snapshot_immutable()');
            DB::statement('ALTER TABLE billing_wallets DROP CONSTRAINT IF EXISTS billing_wallets_financial_state_check');
            DB::statement('ALTER TABLE billing_topups DROP CONSTRAINT IF EXISTS billing_topups_auto_snapshot_check');
            DB::statement('ALTER TABLE billing_topups DROP CONSTRAINT IF EXISTS billing_topups_tax_calculation_ref_check');
        }

        Schema::table('billing_topups', function (Blueprint $table): void {
            $table->dropColumn([
                'auto_recharge_config_version',
                'auto_recharge_episode_id',
                'auto_recharge_threshold',
                'tax_calculation_ref',
                'submission_started_at',
            ]);
        });

        Schema::table('billing_wallets', function (Blueprint $table): void {
            $table->dropColumn(['financial_state', 'financial_review_reason']);
        });
    }

    private function createConstraints(): void
    {
        DB::statement("ALTER TABLE billing_wallets ADD CONSTRAINT billing_wallets_financial_state_check CHECK (financial_state IN ('normal','review_required') AND ((financial_state = 'normal' AND financial_review_reason IS NULL) OR (financial_state = 'review_required' AND financial_review_reason IS NOT NULL)))");
        DB::statement('ALTER TABLE billing_topups ADD CONSTRAINT billing_topups_auto_snapshot_check CHECK ((auto_recharge_config_version IS NULL AND auto_recharge_episode_id IS NULL AND auto_recharge_threshold IS NULL) OR (auto_recharge_config_version >= 1 AND auto_recharge_episode_id IS NOT NULL AND auto_recharge_threshold >= 5))');
        DB::statement('ALTER TABLE billing_topups ADD CONSTRAINT billing_topups_tax_calculation_ref_check CHECK (tax_calculation_ref IS NULL OR length(tax_calculation_ref) > 0)');

        DB::unprepared(<<<'SQL'
            CREATE OR REPLACE FUNCTION billing_topups_payment_snapshot_immutable() RETURNS trigger AS $$
            BEGIN
                IF OLD.tax_calculation_ref IS NOT NULL AND NEW.tax_calculation_ref IS DISTINCT FROM OLD.tax_calculation_ref THEN
                    RAISE EXCEPTION 'billing topup tax calculation is immutable' USING ERRCODE = 'restrict_violation';
                END IF;

                IF OLD.auto_recharge_config_version IS NOT NULL AND NEW.auto_recharge_config_version IS DISTINCT FROM OLD.auto_recharge_config_version THEN
                    RAISE EXCEPTION 'billing topup automatic configuration is immutable' USING ERRCODE = 'restrict_violation';
                END IF;

                IF OLD.auto_recharge_episode_id IS NOT NULL AND NEW.auto_recharge_episode_id IS DISTINCT FROM OLD.auto_recharge_episode_id THEN
                    RAISE EXCEPTION 'billing topup automatic episode is immutable' USING ERRCODE = 'restrict_violation';
                END IF;

                IF OLD.auto_recharge_threshold IS NOT NULL AND NEW.auto_recharge_threshold IS DISTINCT FROM OLD.auto_recharge_threshold THEN
                    RAISE EXCEPTION 'billing topup automatic threshold is immutable' USING ERRCODE = 'restrict_violation';
                END IF;

                RETURN NEW;
            END;
            $$ LANGUAGE plpgsql;

            DROP TRIGGER IF EXISTS billing_topups_payment_snapshot_immutable ON billing_topups;

            CREATE TRIGGER billing_topups_payment_snapshot_immutable
                BEFORE UPDATE OF tax_calculation_ref, auto_recharge_config_version, auto_recharge_episode_id, auto_recharge_threshold
                ON billing_topups
                FOR EACH ROW
                EXECUTE FUNCTION billing_topups_payment_snapshot_immutable();
            SQL);
    }
};
