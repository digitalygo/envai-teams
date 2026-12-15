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
        Schema::create('chat_protected_ocr_attempts', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('project_id', 30);
            $table->string('workspace_id', 40);
            $table->string('chat_id', 40);
            $table->string('input_id', 40);
            $table->string('attachment_id', 40);
            $table->unsignedBigInteger('revision');
            $table->string('original_sha256', 64);
            $table->unsignedBigInteger('original_bytes');
            $table->string('turn_id', 80);
            $table->string('api_key_id', 30);
            $table->string('status', 20);
            $table->timestampTz('submitted_at')->nullable();
            $table->timestampTz('completed_at')->nullable();
            $table->text('receipt_sealed')->nullable();
            $table->timestampTz('expires_at');
            $table->timestampsTz();
            $table->unique(['input_id', 'attachment_id'], 'chat_protected_ocr_attempts_input_attachment_unique');
            $table->index('expires_at', 'chat_protected_ocr_attempts_expires');
            $table->index(['project_id', 'input_id'], 'chat_protected_ocr_attempts_project_input');
            $table->foreign('input_id')->references('id')->on('chat_message_inputs')->cascadeOnDelete();
            $table->foreign(['workspace_id', 'project_id'])->references(['id', 'project_id'])->on('workspaces')->restrictOnDelete();
            $table->foreign(['chat_id', 'workspace_id', 'project_id'])->references(['id', 'workspace_id', 'project_id'])->on('chats')->restrictOnDelete();
            $table->foreign(['api_key_id', 'project_id'])->references(['id', 'project_id'])->on('api_keys')->restrictOnDelete();
            $table->foreign('project_id')->references('id')->on('projects')->restrictOnDelete();
        });

        if (DB::getDriverName() === 'pgsql') {
            DB::statement("ALTER TABLE chat_protected_ocr_attempts ADD CONSTRAINT chat_protected_ocr_attempts_status_check CHECK (status IN ('reserved','submitted','completed'))");
            DB::statement('ALTER TABLE chat_protected_ocr_attempts ADD CONSTRAINT chat_protected_ocr_attempts_revision_check CHECK (revision >= 1)');
            DB::statement('ALTER TABLE chat_protected_ocr_attempts ADD CONSTRAINT chat_protected_ocr_attempts_bytes_check CHECK (original_bytes >= 1)');
            DB::statement("ALTER TABLE chat_protected_ocr_attempts ADD CONSTRAINT chat_protected_ocr_attempts_state_check CHECK ((status = 'reserved' AND submitted_at IS NULL AND completed_at IS NULL AND receipt_sealed IS NULL) OR (status = 'submitted' AND submitted_at IS NOT NULL AND completed_at IS NULL AND receipt_sealed IS NULL) OR (status = 'completed' AND submitted_at IS NOT NULL AND completed_at IS NOT NULL))");
        }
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
            $existing = DB::table('chat_protected_ocr_attempts')->exists();

            if ($existing) {
                throw new RuntimeException('Cannot remove protected OCR attempt state while attempts exist.');
            }

            Schema::dropIfExists('chat_protected_ocr_attempts');
        });
    }
};
