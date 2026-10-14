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
        Schema::create('wiki_sources', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('workspace_id', 40);
            $table->string('user_id', 40);
            $table->string('original_name');
            $table->string('mime_type');
            $table->unsignedBigInteger('byte_size');
            $table->string('original_sha256');
            $table->string('storage_disk');
            $table->string('storage_key');
            $table->text('storage_version_id')->nullable();
            $table->string('lifecycle')->default('uploaded');
            $table->unsignedBigInteger('source_revision')->default(1);
            $table->string('conversion_status')->default('queued');
            $table->string('indexing_status')->default('pending_conversion');
            $table->string('ffs_handle')->nullable();
            $table->unsignedBigInteger('ffs_revision')->nullable();
            $table->string('ffs_checksum')->nullable();
            $table->string('canonical_raw_path');
            $table->timestampTz('withdrawn_at')->nullable();
            $table->timestampTz('deleted_at')->nullable();
            $table->timestampTz('original_deleted_at')->nullable();
            $table->timestampTz('markdown_deleted_at')->nullable();
            $table->jsonb('metadata')->default('{}');
            $table->timestampsTz();
            $table->index('workspace_id');
        });

        Schema::create('wiki_upload_intents', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('workspace_id', 40);
            $table->string('user_id', 40);
            $table->string('idempotency_key');
            $table->string('payload_hash');
            $table->string('file_id', 40);
            $table->string('storage_disk');
            $table->string('storage_key');
            $table->string('original_sha256');
            $table->unsignedBigInteger('byte_size');
            $table->string('original_name');
            $table->string('mime_type');
            $table->string('format');
            $table->string('converter');
            $table->string('converter_version');
            $table->string('status')->default('prepared');
            $table->string('error_code')->nullable();
            $table->timestampsTz();
            $table->unique(['workspace_id', 'idempotency_key'], 'wiki_upload_intents_u0');
            $table->index('workspace_id');
        });

        Schema::create('file_conversion_jobs', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('file_id', 40);
            $table->string('status')->default('queued');
            $table->string('converter');
            $table->string('converter_version');
            $table->unsignedInteger('attempt_count')->default(0);
            $table->string('claim_token')->nullable();
            $table->timestampTz('lease_expires_at')->nullable();
            $table->unsignedBigInteger('fence')->default(0);
            $table->string('mutation_id', 40);
            $table->string('output_handle')->nullable();
            $table->unsignedBigInteger('output_revision')->nullable();
            $table->string('output_checksum')->nullable();
            $table->jsonb('metadata')->default('{}');
            $table->string('error_code')->nullable();
            $table->string('provider_request_id')->nullable();
            $table->string('transcription_id')->nullable();
            $table->string('invocation_id', 40)->nullable();
            $table->timestampTz('next_retry_at')->nullable();
            $table->timestampsTz();
            $table->unique(['file_id'], 'file_conversion_jobs_u0');
        });

        Schema::create('file_conversion_attempts', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('conversion_job_id', 40);
            $table->string('invocation_id', 40)->nullable();
            $table->string('provider');
            $table->string('provider_account');
            $table->string('status')->default('prepared');
            $table->string('request_id')->nullable();
            $table->string('transcription_id')->nullable();
            $table->unsignedInteger('segment_index')->default(0);
            $table->decimal('offset_seconds', 30, 12)->nullable();
            $table->decimal('duration_seconds', 30, 12)->nullable();
            $table->string('raw_result_mutation_id', 40);
            $table->string('output_handle')->nullable();
            $table->unsignedBigInteger('output_revision')->nullable();
            $table->string('output_checksum')->nullable();
            $table->jsonb('metadata')->default('{}');
            $table->string('callback_sha256')->nullable();
            $table->string('callback_storage_key')->nullable();
            $table->timestampTz('callback_received_at')->nullable();
            $table->timestampsTz();
            $table->unique(['provider', 'provider_account', 'request_id'], 'file_conversion_attempts_u0');
        });

        Schema::create('wiki_workspace_state', function (Blueprint $table): void {
            $table->string('workspace_id', 40)->primary();
            $table->unsignedBigInteger('catalog_revision')->default(0);
            $table->unsignedBigInteger('next_queue_sequence')->default(0);
            $table->string('active_operation_id', 40)->nullable();
            $table->timestampsTz();
            $table->index('workspace_id');
        });

        Schema::create('wiki_operations', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('user_id', 40);
            $table->string('workspace_id', 40);
            $table->string('kind');
            $table->string('status')->default('queued');
            $table->unsignedBigInteger('queue_sequence');
            $table->string('idempotency_key');
            $table->string('payload_hash');
            $table->text('webhook_url');
            $table->string('claim_token')->nullable();
            $table->unsignedBigInteger('fence')->default(0);
            $table->timestampTz('lease_expires_at')->nullable();
            $table->unsignedInteger('attempt_count')->default(0);
            $table->timestampTz('next_retry_at')->nullable();
            $table->string('phase')->nullable();
            $table->jsonb('phase_results')->default('{}');
            $table->unsignedInteger('inbox_batch_size')->default(25);
            $table->unsignedInteger('outbox_batch_size')->default(10);
            $table->timestampTz('started_at')->nullable();
            $table->timestampTz('finished_at')->nullable();
            $table->string('error_code')->nullable();
            $table->timestampsTz();
            $table->unique(['workspace_id', 'idempotency_key'], 'wiki_operations_u0');
            $table->unique(['workspace_id', 'queue_sequence'], 'wiki_operations_u1');
            $table->index('workspace_id');
        });

        Schema::create('wiki_operation_files', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('operation_id', 40);
            $table->string('workspace_id', 40);
            $table->string('file_id', 40);
            $table->string('phase');
            $table->unsignedBigInteger('ordinal');
            $table->unsignedBigInteger('batch_index');
            $table->string('assigned_path');
            $table->unsignedBigInteger('source_revision');
            $table->string('status')->default('pending');
            $table->string('category_id', 40)->nullable();
            $table->string('classification_status')->nullable();
            $table->timestampTz('cleaning_confirmed_at')->nullable();
            $table->string('inbox_mutation_id', 40)->nullable();
            $table->string('outbox_mutation_id', 40)->nullable();
            $table->string('error_code')->nullable();
            $table->timestampsTz();
            $table->unique(['operation_id', 'phase', 'file_id'], 'wiki_operation_files_u0');
            $table->index('workspace_id');
        });

        Schema::create('wiki_classifications', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('operation_id', 40);
            $table->string('file_id', 40);
            $table->string('category_id', 40)->nullable();
            $table->boolean('is_new_category')->default(false);
            $table->unsignedBigInteger('catalog_revision');
            $table->string('invocation_id', 40)->nullable();
            $table->unsignedInteger('attempt');
            $table->string('status');
            $table->string('error_code')->nullable();
            $table->timestampsTz();
            $table->unique(['operation_id', 'file_id', 'attempt'], 'wiki_classifications_u0');
        });

        Schema::create('wiki_categories', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('workspace_id', 40);
            $table->string('user_id', 40);
            $table->string('name');
            $table->text('description');
            $table->unsignedBigInteger('revision')->default(1);
            $table->timestampsTz();
            $table->index('workspace_id');
        });

        Schema::create('wiki_category_entries', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('workspace_id', 40);
            $table->string('category_id', 40);
            $table->string('type');
            $table->string('target_id', 40);
            $table->string('canonical_path');
            $table->text('description');
            $table->timestampTz('inserted_at');
            $table->timestampsTz();
            $table->unique(['workspace_id', 'category_id', 'type', 'canonical_path'], 'wiki_category_entries_u0');
            $table->index('workspace_id');
        });

        Schema::create('wiki_artifacts', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('workspace_id', 40);
            $table->string('user_id', 40);
            $table->string('ffs_handle');
            $table->string('path');
            $table->string('status')->default('live');
            $table->unsignedBigInteger('revision');
            $table->string('checksum');
            $table->timestampsTz();
            $table->index('workspace_id');
        });

        Schema::create('wiki_mutation_intents', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('workspace_id', 40);
            $table->string('user_id', 40);
            $table->string('operation_id', 40)->nullable();
            $table->string('file_id', 40)->nullable();
            $table->string('artifact_id', 40)->nullable();
            $table->string('category_id', 40)->nullable();
            $table->string('kind');
            $table->string('payload_hash');
            $table->unsignedBigInteger('expected_revision')->nullable();
            $table->string('priority');
            $table->string('status')->default('queued');
            $table->string('claim_token')->nullable();
            $table->unsignedBigInteger('fence')->default(0);
            $table->timestampTz('lease_expires_at')->nullable();
            $table->unsignedInteger('attempt_count')->default(0);
            $table->timestampTz('next_retry_at')->nullable();
            $table->jsonb('receipt')->nullable();
            $table->jsonb('metadata')->default('{}');
            $table->string('error_code')->nullable();
            $table->timestampsTz();
            $table->index('workspace_id');
        });

        Schema::create('ai_invocations', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('attempt_id');
            $table->string('logical_request_id');
            $table->string('previous_invocation_id', 40)->nullable();
            $table->string('user_id', 40);
            $table->string('workspace_id', 40);
            $table->string('origin_type');
            $table->string('origin_id', 40);
            $table->string('phase')->nullable();
            $table->string('purpose');
            $table->string('provider');
            $table->string('provider_account');
            $table->string('requested_model');
            $table->string('resolved_model')->nullable();
            $table->string('provider_request_id')->nullable();
            $table->string('status')->default('prepared');
            $table->jsonb('usage')->default('{}');
            $table->jsonb('metadata')->default('{}');
            $table->string('error_code')->nullable();
            $table->timestampTz('started_at');
            $table->timestampTz('finished_at')->nullable();
            $table->unsignedBigInteger('revision')->default(1);
            $table->timestampsTz();
            $table->unique(['attempt_id'], 'ai_invocations_u0');
            $table->index('workspace_id');
        });

        Schema::create('usage_cost_observations', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('invocation_id', 40);
            $table->string('observation_key');
            $table->string('payload_hash');
            $table->string('provenance');
            $table->string('currency')->nullable();
            $table->decimal('amount', 30, 12)->nullable();
            $table->string('tariff_id')->nullable();
            $table->string('tariff_version')->nullable();
            $table->jsonb('units')->default('{}');
            $table->jsonb('formula')->default('{}');
            $table->string('reason')->nullable();
            $table->timestampTz('observed_at');
            $table->timestampsTz();
            $table->unique(['invocation_id', 'observation_key'], 'usage_cost_observations_u0');
        });

        Schema::create('ai_usage_scopes', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('user_id', 40);
            $table->string('workspace_id', 40);
            $table->string('origin_type');
            $table->string('origin_id', 40);
            $table->string('status')->default('open');
            $table->unsignedBigInteger('revision')->default(1);
            $table->string('chat_id', 40)->nullable();
            $table->timestampTz('close_requested_at')->nullable();
            $table->timestampsTz();
            $table->unique(['origin_type', 'origin_id'], 'ai_usage_scopes_u0');
            $table->index('workspace_id');
        });

        Schema::create('wiki_webhook_events', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('operation_id', 40);
            $table->string('workspace_id', 40);
            $table->string('event_type');
            $table->string('transition_key');
            $table->text('payload');
            $table->string('payload_sha256');
            $table->string('delivery_status')->default('pending');
            $table->string('claim_token')->nullable();
            $table->timestampTz('lease_expires_at')->nullable();
            $table->unsignedInteger('attempt_count')->default(0);
            $table->timestampTz('next_attempt_at')->nullable();
            $table->timestampTz('first_attempt_at')->nullable();
            $table->timestampTz('delivered_at')->nullable();
            $table->string('error_code')->nullable();
            $table->timestampsTz();
            $table->unique(['transition_key'], 'wiki_webhook_events_u0');
            $table->index('workspace_id');
        });

        Schema::create('wiki_webhook_delivery_attempts', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('event_id', 40);
            $table->unsignedInteger('attempt_number');
            $table->string('claim_token');
            $table->timestampTz('started_at');
            $table->timestampTz('finished_at')->nullable();
            $table->string('outcome')->nullable();
            $table->unsignedInteger('http_status')->nullable();
            $table->string('error_code')->nullable();
            $table->timestampTz('next_retry_at')->nullable();
            $table->timestampsTz();
            $table->unique(['event_id', 'attempt_number'], 'wiki_webhook_delivery_attempts_u0');
        });

        Schema::table('wiki_sources', function (Blueprint $table): void {
            $table->foreign('workspace_id')->references('id')->on('workspaces')->restrictOnDelete();
        });
        Schema::table('wiki_upload_intents', function (Blueprint $table): void {
            $table->foreign('workspace_id')->references('id')->on('workspaces')->restrictOnDelete();
        });
        Schema::table('wiki_workspace_state', function (Blueprint $table): void {
            $table->foreign('workspace_id')->references('id')->on('workspaces')->restrictOnDelete();
        });
        Schema::table('wiki_operations', function (Blueprint $table): void {
            $table->foreign('workspace_id')->references('id')->on('workspaces')->restrictOnDelete();
        });
        Schema::table('wiki_categories', function (Blueprint $table): void {
            $table->foreign('workspace_id')->references('id')->on('workspaces')->restrictOnDelete();
        });
        Schema::table('wiki_artifacts', function (Blueprint $table): void {
            $table->foreign('workspace_id')->references('id')->on('workspaces')->restrictOnDelete();
        });
        Schema::table('wiki_category_entries', function (Blueprint $table): void {
            $table->foreign('workspace_id')->references('id')->on('workspaces')->restrictOnDelete();
        });
        Schema::table('wiki_mutation_intents', function (Blueprint $table): void {
            $table->foreign('workspace_id')->references('id')->on('workspaces')->restrictOnDelete();
        });
        Schema::table('ai_invocations', function (Blueprint $table): void {
            $table->foreign('workspace_id')->references('id')->on('workspaces')->restrictOnDelete();
        });
        Schema::table('ai_usage_scopes', function (Blueprint $table): void {
            $table->foreign('workspace_id')->references('id')->on('workspaces')->restrictOnDelete();
        });
        Schema::table('wiki_webhook_events', function (Blueprint $table): void {
            $table->foreign('workspace_id')->references('id')->on('workspaces')->restrictOnDelete();
        });
        Schema::table('file_conversion_jobs', function (Blueprint $table): void {
            $table->foreign('file_id')->references('id')->on('wiki_sources')->restrictOnDelete();
        });
        Schema::table('file_conversion_attempts', function (Blueprint $table): void {
            $table->foreign('conversion_job_id')->references('id')->on('file_conversion_jobs')->restrictOnDelete();
        });
        Schema::table('wiki_operation_files', function (Blueprint $table): void {
            $table->foreign('operation_id')->references('id')->on('wiki_operations')->restrictOnDelete();
        });
        Schema::table('wiki_operation_files', function (Blueprint $table): void {
            $table->foreign('file_id')->references('id')->on('wiki_sources')->restrictOnDelete();
        });
        Schema::table('wiki_classifications', function (Blueprint $table): void {
            $table->foreign('operation_id')->references('id')->on('wiki_operations')->restrictOnDelete();
        });
        Schema::table('wiki_category_entries', function (Blueprint $table): void {
            $table->foreign('category_id')->references('id')->on('wiki_categories')->restrictOnDelete();
        });
        Schema::table('usage_cost_observations', function (Blueprint $table): void {
            $table->foreign('invocation_id')->references('id')->on('ai_invocations')->restrictOnDelete();
        });
        Schema::table('wiki_webhook_events', function (Blueprint $table): void {
            $table->foreign('operation_id')->references('id')->on('wiki_operations')->restrictOnDelete();
        });
        Schema::table('wiki_webhook_delivery_attempts', function (Blueprint $table): void {
            $table->foreign('event_id')->references('id')->on('wiki_webhook_events')->restrictOnDelete();
        });
        if (DB::getDriverName() === 'pgsql') {
            DB::statement("ALTER TABLE wiki_sources ADD CONSTRAINT wiki_sources_domain_check CHECK (lifecycle IN ('uploaded','inbox','raw','outbox','deleting','deleted') AND conversion_status IN ('queued','running','completed','failed') AND indexing_status IN ('pending_conversion','pending','processed','withdrawn','failed') AND source_revision > 0 AND byte_size BETWEEN 0 AND 1000000000)");
            DB::statement("ALTER TABLE wiki_operations ADD CONSTRAINT wiki_operations_domain_check CHECK (kind IN ('inbox','outbox','sync') AND status IN ('queued','running','completed','failed') AND inbox_batch_size > 0 AND outbox_batch_size > 0)");
            DB::statement("ALTER TABLE wiki_category_entries ADD CONSTRAINT wiki_category_entries_domain_check CHECK (type IN ('raw','artifact') AND length(trim(description)) > 0)");
            DB::statement('ALTER TABLE wiki_categories ADD CONSTRAINT wiki_categories_domain_check CHECK (length(trim(name)) > 0 AND length(trim(description)) > 0)');
            DB::statement("ALTER TABLE wiki_artifacts ADD CONSTRAINT wiki_artifacts_domain_check CHECK (status IN ('live','deleting','deleted') AND revision > 0)");
            DB::statement("ALTER TABLE usage_cost_observations ADD CONSTRAINT usage_cost_observations_domain_check CHECK (((provenance = 'unknown' AND amount IS NULL) OR (provenance IN ('provider_reported','tariff_calculated') AND amount IS NOT NULL AND amount >= 0 AND currency IS NOT NULL)))");
        }
        DB::statement("CREATE UNIQUE INDEX wiki_one_running_workspace ON wiki_operations (workspace_id) WHERE status = 'running'");
        DB::statement("CREATE UNIQUE INDEX wiki_artifacts_live_path ON wiki_artifacts (workspace_id, path) WHERE status <> 'deleted'");
    }

    public function down(): void
    {
        Schema::dropIfExists('wiki_webhook_delivery_attempts');
        Schema::dropIfExists('wiki_webhook_events');
        Schema::dropIfExists('ai_usage_scopes');
        Schema::dropIfExists('usage_cost_observations');
        Schema::dropIfExists('ai_invocations');
        Schema::dropIfExists('wiki_mutation_intents');
        Schema::dropIfExists('wiki_artifacts');
        Schema::dropIfExists('wiki_category_entries');
        Schema::dropIfExists('wiki_categories');
        Schema::dropIfExists('wiki_classifications');
        Schema::dropIfExists('wiki_operation_files');
        Schema::dropIfExists('wiki_operations');
        Schema::dropIfExists('wiki_workspace_state');
        Schema::dropIfExists('file_conversion_attempts');
        Schema::dropIfExists('file_conversion_jobs');
        Schema::dropIfExists('wiki_upload_intents');
        Schema::dropIfExists('wiki_sources');
    }
};
