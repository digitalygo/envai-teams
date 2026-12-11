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
        Schema::table('billing_reservations', function (Blueprint $table): void {
            $table->string('admission_mode', 32)->default('reserved');
        });

        DB::statement('ALTER TABLE billing_reservations DROP CONSTRAINT IF EXISTS billing_reservations_amounts_check');
        DB::statement("ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservations_amounts_check CHECK (currency = 'EUR' AND max_amount >= 0 AND (settled_amount IS NULL OR settled_amount >= 0) AND (source_amount IS NULL OR source_amount >= 0) AND media_aggregated_amount >= 0)");
        DB::statement("ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservations_admission_mode_check CHECK (admission_mode IN ('reserved','mistral_ocr_no_hold'))");
        DB::statement("ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservations_admission_amount_check CHECK ((admission_mode = 'reserved' AND max_amount > 0) OR (admission_mode = 'mistral_ocr_no_hold' AND max_amount = 0))");
        DB::statement("ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservations_no_hold_source_check CHECK (admission_mode <> 'mistral_ocr_no_hold' OR (origin_type = 'upload' AND source_kind = 'ai_invocation' AND invocation_id IS NOT NULL AND image_generation_request_id IS NULL AND owner_token IS NOT NULL AND claim_token IS NOT NULL AND fence IS NOT NULL AND media_aggregate_state IS NULL AND media_aggregated_amount = 0 AND media_admission_day IS NULL AND media_category IS NULL))");
    }

    public function down(): void
    {
        $incompatible = DB::table('billing_reservations')
            ->where('admission_mode', 'mistral_ocr_no_hold')
            ->orWhere('max_amount', '<=', 0)
            ->count();

        if ($incompatible > 0) {
            throw new RuntimeException('Cannot remove billing admission modes while zero-held Mistral OCR admissions exist.');
        }

        DB::statement('ALTER TABLE billing_reservations DROP CONSTRAINT IF EXISTS billing_reservations_no_hold_source_check');
        DB::statement('ALTER TABLE billing_reservations DROP CONSTRAINT IF EXISTS billing_reservations_admission_amount_check');
        DB::statement('ALTER TABLE billing_reservations DROP CONSTRAINT IF EXISTS billing_reservations_admission_mode_check');
        DB::statement('ALTER TABLE billing_reservations DROP CONSTRAINT IF EXISTS billing_reservations_amounts_check');
        Schema::table('billing_reservations', function (Blueprint $table): void {
            $table->dropColumn('admission_mode');
        });
        DB::statement("ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservations_amounts_check CHECK (currency = 'EUR' AND max_amount > 0 AND (settled_amount IS NULL OR settled_amount >= 0) AND (source_amount IS NULL OR source_amount >= 0) AND media_aggregated_amount >= 0)");
    }
};
