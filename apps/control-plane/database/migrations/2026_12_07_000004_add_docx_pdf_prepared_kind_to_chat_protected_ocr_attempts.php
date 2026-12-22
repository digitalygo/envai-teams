<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    private const PRIOR_PREPARED_CHECK = "(prepared_kind IS NULL AND prepared_source_format IS NULL AND prepared_sha256 IS NULL AND prepared_bytes IS NULL AND prepared_pages IS NULL AND prepared_storage_key IS NULL AND prepared_storage_version_id IS NULL AND prepared_object_pruned_at IS NULL) OR (prepared_kind = 'direct' AND prepared_source_format IS NOT NULL AND prepared_sha256 IS NOT NULL AND prepared_bytes IS NOT NULL AND prepared_bytes >= 1 AND ((prepared_storage_key IS NOT NULL AND prepared_object_pruned_at IS NULL) OR (prepared_storage_key IS NULL AND prepared_storage_version_id IS NULL AND prepared_object_pruned_at IS NOT NULL))) OR (prepared_kind = 'spreadsheet_pdf' AND prepared_source_format IS NOT NULL AND prepared_sha256 IS NOT NULL AND prepared_bytes IS NOT NULL AND prepared_bytes >= 1 AND prepared_pages IS NOT NULL AND prepared_pages >= 1 AND ((prepared_storage_key IS NOT NULL AND prepared_object_pruned_at IS NULL) OR (prepared_storage_key IS NULL AND prepared_storage_version_id IS NULL AND prepared_object_pruned_at IS NOT NULL)))";

    private const DOCX_PDF_PREPARED_BRANCH = "prepared_kind = 'docx_pdf' AND prepared_source_format IS NOT NULL AND prepared_source_format = 'docx' AND prepared_sha256 IS NOT NULL AND prepared_bytes IS NOT NULL AND prepared_bytes >= 1 AND prepared_pages IS NOT NULL AND prepared_pages >= 1 AND ((prepared_storage_key IS NOT NULL AND prepared_object_pruned_at IS NULL) OR (prepared_storage_key IS NULL AND prepared_storage_version_id IS NULL AND prepared_object_pruned_at IS NOT NULL))";

    public function up(): void
    {
        if (DB::getDriverName() !== 'pgsql') {
            return;
        }

        DB::transaction(function (): void {
            DB::statement('LOCK TABLE chat_protected_ocr_attempts IN ACCESS EXCLUSIVE MODE');
            DB::statement('ALTER TABLE chat_protected_ocr_attempts DROP CONSTRAINT IF EXISTS chat_protected_ocr_attempts_prepared_check');
            DB::statement('ALTER TABLE chat_protected_ocr_attempts ADD CONSTRAINT chat_protected_ocr_attempts_prepared_check CHECK (('.self::PRIOR_PREPARED_CHECK.') OR ('.self::DOCX_PDF_PREPARED_BRANCH.'))');
        });
    }

    public function down(): void
    {
        DB::transaction(function (): void {
            if (! Schema::hasTable('chat_protected_ocr_attempts')) {
                return;
            }
            if (DB::getDriverName() === 'pgsql') {
                DB::statement('LOCK TABLE chat_protected_ocr_attempts IN ACCESS EXCLUSIVE MODE');
            }
            $derived = DB::table('chat_protected_ocr_attempts')->where('prepared_kind', 'docx_pdf')->count();

            if ($derived > 0) {
                throw new RuntimeException('Cannot remove docx_pdf prepared-kind support while docx_pdf prepared artifacts exist.');
            }

            if (DB::getDriverName() === 'pgsql') {
                DB::statement('ALTER TABLE chat_protected_ocr_attempts DROP CONSTRAINT IF EXISTS chat_protected_ocr_attempts_prepared_check');
                DB::statement('ALTER TABLE chat_protected_ocr_attempts ADD CONSTRAINT chat_protected_ocr_attempts_prepared_check CHECK ('.self::PRIOR_PREPARED_CHECK.')');
            }
        });
    }
};
