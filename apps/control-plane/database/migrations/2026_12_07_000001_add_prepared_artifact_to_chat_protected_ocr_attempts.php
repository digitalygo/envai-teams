<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    private const PREPARED_CHECK = "(prepared_kind IS NULL AND prepared_source_format IS NULL AND prepared_sha256 IS NULL AND prepared_bytes IS NULL AND prepared_pages IS NULL AND prepared_storage_key IS NULL AND prepared_storage_version_id IS NULL AND prepared_object_pruned_at IS NULL) OR (prepared_kind = 'direct' AND prepared_source_format IS NOT NULL AND prepared_sha256 IS NOT NULL AND prepared_bytes IS NOT NULL AND prepared_bytes >= 1 AND ((prepared_storage_key IS NOT NULL AND prepared_object_pruned_at IS NULL) OR (prepared_storage_key IS NULL AND prepared_storage_version_id IS NULL AND prepared_object_pruned_at IS NOT NULL))) OR (prepared_kind = 'spreadsheet_pdf' AND prepared_source_format IS NOT NULL AND prepared_sha256 IS NOT NULL AND prepared_bytes IS NOT NULL AND prepared_bytes >= 1 AND prepared_pages IS NOT NULL AND prepared_pages >= 1 AND ((prepared_storage_key IS NOT NULL AND prepared_object_pruned_at IS NULL) OR (prepared_storage_key IS NULL AND prepared_storage_version_id IS NULL AND prepared_object_pruned_at IS NOT NULL)))";

    public function up(): void
    {
        Schema::table('chat_protected_ocr_attempts', function (Blueprint $table): void {
            $table->string('prepared_kind', 32)->nullable();
            $table->string('prepared_source_format', 16)->nullable();
            $table->string('prepared_sha256', 64)->nullable();
            $table->unsignedBigInteger('prepared_bytes')->nullable();
            $table->unsignedBigInteger('prepared_pages')->nullable();
            $table->string('prepared_storage_key')->nullable();
            $table->string('prepared_storage_version_id')->nullable();
            $table->timestampTz('prepared_object_pruned_at')->nullable();
            $table->string('failure_code', 64)->nullable();
            $table->timestampTz('work_queued_at')->nullable();
            $table->index(['status', 'work_queued_at'], 'chat_protected_ocr_attempts_work_queue');
        });

        if (DB::getDriverName() !== 'pgsql') {
            return;
        }

        DB::statement('ALTER TABLE chat_protected_ocr_attempts DROP CONSTRAINT IF EXISTS chat_protected_ocr_attempts_state_check');
        DB::statement('ALTER TABLE chat_protected_ocr_attempts DROP CONSTRAINT IF EXISTS chat_protected_ocr_attempts_status_check');
        DB::statement("ALTER TABLE chat_protected_ocr_attempts ADD CONSTRAINT chat_protected_ocr_attempts_status_check CHECK (status IN ('reserved','submitted','completed','failed'))");
        DB::statement("ALTER TABLE chat_protected_ocr_attempts ADD CONSTRAINT chat_protected_ocr_attempts_state_check CHECK ((status = 'reserved' AND submitted_at IS NULL AND completed_at IS NULL AND receipt_sealed IS NULL AND failure_code IS NULL) OR (status = 'submitted' AND submitted_at IS NOT NULL AND completed_at IS NULL AND receipt_sealed IS NULL AND failure_code IS NULL) OR (status = 'completed' AND submitted_at IS NOT NULL AND completed_at IS NOT NULL AND failure_code IS NULL) OR (status = 'failed' AND completed_at IS NOT NULL AND receipt_sealed IS NULL AND failure_code IS NOT NULL))");
        DB::statement('ALTER TABLE chat_protected_ocr_attempts ADD CONSTRAINT chat_protected_ocr_attempts_prepared_check CHECK ('.self::PREPARED_CHECK.')');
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
            $prepared = DB::table('chat_protected_ocr_attempts')->whereNotNull('prepared_kind')->count();
            $failed = DB::table('chat_protected_ocr_attempts')->where('status', 'failed')->count();

            if ($prepared > 0 || $failed > 0) {
                throw new RuntimeException('Cannot remove prepared protected OCR artifact bindings or failed attempts while they exist.');
            }

            if (DB::getDriverName() === 'pgsql') {
                DB::statement('ALTER TABLE chat_protected_ocr_attempts DROP CONSTRAINT IF EXISTS chat_protected_ocr_attempts_prepared_check');
                DB::statement('ALTER TABLE chat_protected_ocr_attempts DROP CONSTRAINT IF EXISTS chat_protected_ocr_attempts_state_check');
                DB::statement('ALTER TABLE chat_protected_ocr_attempts DROP CONSTRAINT IF EXISTS chat_protected_ocr_attempts_status_check');
                DB::statement("ALTER TABLE chat_protected_ocr_attempts ADD CONSTRAINT chat_protected_ocr_attempts_status_check CHECK (status IN ('reserved','submitted','completed'))");
                DB::statement("ALTER TABLE chat_protected_ocr_attempts ADD CONSTRAINT chat_protected_ocr_attempts_state_check CHECK ((status = 'reserved' AND submitted_at IS NULL AND completed_at IS NULL AND receipt_sealed IS NULL) OR (status = 'submitted' AND submitted_at IS NOT NULL AND completed_at IS NULL AND receipt_sealed IS NULL) OR (status = 'completed' AND submitted_at IS NOT NULL AND completed_at IS NOT NULL))");
            }

            Schema::table('chat_protected_ocr_attempts', function (Blueprint $table): void {
                $table->dropIndex('chat_protected_ocr_attempts_work_queue');
                $table->dropColumn([
                    'prepared_kind',
                    'prepared_source_format',
                    'prepared_sha256',
                    'prepared_bytes',
                    'prepared_pages',
                    'prepared_storage_key',
                    'prepared_storage_version_id',
                    'prepared_object_pruned_at',
                    'failure_code',
                    'work_queued_at',
                ]);
            });
        });
    }
};
