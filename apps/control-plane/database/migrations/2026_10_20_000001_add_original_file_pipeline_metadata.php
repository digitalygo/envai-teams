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
        Schema::table('chat_message_inputs', function (Blueprint $table): void {
            $table->jsonb('private_files')->default('[]');
            $table->jsonb('snapshot_plan')->default('[]');
            $table->string('snapshot_state')->default('ready');
            $table->unsignedBigInteger('snapshot_fence')->default(0);
            $table->string('snapshot_claim_token', 64)->nullable();
            $table->timestampTz('snapshot_lease_expires_at')->nullable();
            $table->unsignedSmallInteger('draft_retention_hours')->default(24);
            $table->index(['snapshot_state', 'snapshot_lease_expires_at'], 'chat_message_inputs_snapshot_claim');
        });
        if (DB::getDriverName() === 'pgsql') {
            DB::statement("ALTER TABLE chat_message_inputs ADD CONSTRAINT chat_message_inputs_snapshot_state_check CHECK (snapshot_state IN ('pending','ready','deleting'))");
        }
        Schema::table('wiki_upload_intents', function (Blueprint $table): void {
            $table->string('processing')->default('convert');
        });
        if (DB::getDriverName() === 'pgsql') {
            DB::statement('ALTER TABLE wiki_sources DROP CONSTRAINT IF EXISTS wiki_sources_domain_check');
            DB::statement("ALTER TABLE wiki_sources ADD CONSTRAINT wiki_sources_domain_check CHECK (lifecycle IN ('uploaded','inbox','raw','outbox','deleting','deleted') AND conversion_status IN ('queued','running','completed','failed','not_required') AND indexing_status IN ('pending_conversion','pending','processed','withdrawn','failed') AND source_revision > 0 AND byte_size BETWEEN 0 AND 1000000000)");
        }
    }

    public function down(): void
    {
        if (DB::getDriverName() === 'pgsql') {
            DB::statement('ALTER TABLE chat_message_inputs DROP CONSTRAINT IF EXISTS chat_message_inputs_snapshot_state_check');
            DB::statement('ALTER TABLE wiki_sources DROP CONSTRAINT IF EXISTS wiki_sources_domain_check');
            DB::statement("ALTER TABLE wiki_sources ADD CONSTRAINT wiki_sources_domain_check CHECK (lifecycle IN ('uploaded','inbox','raw','outbox','deleting','deleted') AND conversion_status IN ('queued','running','completed','failed') AND indexing_status IN ('pending_conversion','pending','processed','withdrawn','failed') AND source_revision > 0 AND byte_size BETWEEN 0 AND 1000000000)");
        }
        Schema::table('wiki_upload_intents', function (Blueprint $table): void {
            $table->dropColumn('processing');
        });
        Schema::table('chat_message_inputs', function (Blueprint $table): void {
            $table->dropIndex('chat_message_inputs_snapshot_claim');
            $table->dropColumn(['private_files', 'snapshot_plan', 'snapshot_state', 'snapshot_fence', 'snapshot_claim_token', 'snapshot_lease_expires_at', 'draft_retention_hours']);
        });
    }
};
