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
        Schema::create('chat_attachments', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('user_id', 40);
            $table->foreign('user_id')->references('id')->on('users')->restrictOnDelete();
            $table->string('workspace_id', 40);
            $table->string('chat_id', 40);
            $table->string('idempotency_key', 255);
            $table->string('payload_hash', 64);
            $table->string('original_name');
            $table->string('mime_type');
            $table->unsignedBigInteger('byte_size');
            $table->string('original_sha256', 64);
            $table->string('storage_disk');
            $table->text('storage_key');
            $table->string('storage_version_id')->nullable();
            $table->string('lifecycle')->default('staging');
            $table->string('conversion_status')->default('queued');
            $table->unsignedBigInteger('source_revision')->default(1);
            $table->jsonb('metadata')->default('{}');
            $table->timestampTz('withdrawn_at')->nullable();
            $table->timestampTz('expires_at');
            $table->timestampTz('attached_at')->nullable();
            $table->timestampTz('deleted_at')->nullable();
            $table->timestampsTz();
            $table->unique(['chat_id', 'idempotency_key']);
            $table->foreign('workspace_id')->references('id')->on('workspaces')->restrictOnDelete();
            $table->foreign('chat_id')->references('id')->on('chats')->restrictOnDelete();
        });
        Schema::table('file_conversion_jobs', function (Blueprint $table): void {
            $table->string('file_id', 40)->nullable()->change();
            $table->string('chat_attachment_id', 40)->nullable()->unique();
            $table->string('active_attempt_id', 40)->nullable();
            $table->foreign('chat_attachment_id')->references('id')->on('chat_attachments')->restrictOnDelete();
        });
        Schema::create('chat_message_inputs', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('user_id', 40);
            $table->string('workspace_id', 40);
            $table->string('chat_id', 40);
            $table->string('idempotency_key', 255);
            $table->string('payload_hash', 64);
            $table->string('turn_id', 40)->unique();
            $table->text('message');
            $table->text('prepared_input');
            $table->jsonb('manifest');
            $table->timestampTz('accepted_at')->nullable();
            $table->unsignedInteger('retention_days')->default(14);
            $table->timestampsTz();
            $table->unique(['chat_id', 'idempotency_key']);
            $table->foreign('chat_id')->references('id')->on('chats')->restrictOnDelete();
        });
        Schema::table('wiki_operation_files', function (Blueprint $table): void {
            $table->string('active_attempt_id', 40)->nullable();
            $table->unsignedBigInteger('attempt_fence')->default(0);
        });
        Schema::create('wiki_file_attempts', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('operation_id', 40);
            $table->string('file_id', 40);
            $table->string('phase');
            $table->string('model');
            $table->unsignedBigInteger('fence');
            $table->string('status')->default('running');
            $table->string('error_code')->nullable();
            $table->timestampTz('lease_expires_at');
            $table->timestampsTz();
            $table->foreign('operation_id')->references('id')->on('wiki_operations')->restrictOnDelete();
        });
        Schema::table('wiki_operations', function (Blueprint $table): void {
            $table->jsonb('retry_state')->default('{}');
        });
        if (DB::getDriverName() === 'pgsql') {
            DB::statement('ALTER TABLE file_conversion_jobs ADD CONSTRAINT conversion_owner_check CHECK ((file_id IS NULL) <> (chat_attachment_id IS NULL))');
        }
    }

    public function down(): void
    {
        Schema::table('wiki_operations', fn (Blueprint $table) => $table->dropColumn('retry_state'));
        Schema::dropIfExists('wiki_file_attempts');
        Schema::table('wiki_operation_files', fn (Blueprint $table) => $table->dropColumn(['active_attempt_id', 'attempt_fence']));
        Schema::dropIfExists('chat_message_inputs');
        if (DB::getDriverName() === 'pgsql') {
            DB::statement('ALTER TABLE file_conversion_jobs DROP CONSTRAINT conversion_owner_check');
        }
        Schema::table('file_conversion_jobs', function (Blueprint $table): void {
            $table->dropForeign(['chat_attachment_id']);
            $table->dropColumn(['chat_attachment_id', 'active_attempt_id']);
        });
        Schema::dropIfExists('chat_attachments');
    }
};
