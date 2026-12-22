<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Support\Facades\DB;

return new class extends Migration
{
    public function up(): void
    {
        DB::statement('ALTER TABLE billing_reservations DROP CONSTRAINT IF EXISTS billing_reservations_no_hold_source_check');
        DB::statement("ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservations_no_hold_source_check CHECK (admission_mode <> 'mistral_ocr_no_hold' OR ((origin_type = 'upload' OR (origin_type = 'turn' AND origin_id = turn_id AND source_id = invocation_id AND turn_id IS NOT NULL AND chat_id IS NOT NULL AND workspace_id IS NOT NULL)) AND source_kind = 'ai_invocation' AND invocation_id IS NOT NULL AND image_generation_request_id IS NULL AND owner_token IS NOT NULL AND claim_token IS NOT NULL AND fence IS NOT NULL AND media_aggregate_state IS NULL AND media_aggregated_amount = 0 AND media_admission_day IS NULL AND media_category IS NULL))");
    }

    public function down(): void
    {
        DB::transaction(function (): void {
            if (DB::getDriverName() === 'pgsql') {
                DB::statement('LOCK TABLE billing_reservations IN ACCESS EXCLUSIVE MODE');
            }
            $turnNoHold = DB::table('billing_reservations')
                ->where('admission_mode', 'mistral_ocr_no_hold')
                ->where('origin_type', 'turn')
                ->count();

            if ($turnNoHold > 0) {
                throw new RuntimeException('Cannot remove turn Mistral OCR no-hold support while turn zero-held admissions exist.');
            }

            DB::statement('ALTER TABLE billing_reservations DROP CONSTRAINT IF EXISTS billing_reservations_no_hold_source_check');
            DB::statement("ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservations_no_hold_source_check CHECK (admission_mode <> 'mistral_ocr_no_hold' OR (origin_type = 'upload' AND source_kind = 'ai_invocation' AND invocation_id IS NOT NULL AND image_generation_request_id IS NULL AND owner_token IS NOT NULL AND claim_token IS NOT NULL AND fence IS NOT NULL AND media_aggregate_state IS NULL AND media_aggregated_amount = 0 AND media_admission_day IS NULL AND media_category IS NULL))");
        });
    }
};
