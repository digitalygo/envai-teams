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
        Schema::table('ai_invocations', function (Blueprint $table): void {
            $table->string('owner_token', 80)->nullable();
            $table->timestampTz('lease_expires_at')->nullable();
            $table->index(['status', 'lease_expires_at'], 'ai_invocations_owner_lease');
        });
        Schema::create('execution_turn_journal', function (Blueprint $table): void {
            $table->string('turn_id', 80)->primary();
            $table->string('chat_id', 40);
            $table->string('user_id', 40);
            $table->string('workspace_id', 40);
            $table->string('team_id', 40);
            $table->string('claim_token', 80)->nullable();
            $table->unsignedBigInteger('fence')->default(1);
            $table->timestampTz('lease_expires_at')->nullable();
            $table->string('status', 20)->default('running');
            $table->timestampTz('started_at');
            $table->timestampTz('finished_at')->nullable();
            $table->string('terminal_event_type', 80)->nullable();
            $table->jsonb('terminal_payload')->nullable();
            $table->jsonb('completion_payload')->nullable();
            $table->string('error_code', 120)->nullable();
            $table->timestampsTz();
            $table->index(['status', 'lease_expires_at']);
            $table->index(['user_id', 'workspace_id', 'chat_id']);
            $table->foreign('workspace_id')->references('id')->on('workspaces')->restrictOnDelete();
            $table->foreign('chat_id')->references('id')->on('chats')->restrictOnDelete();
        });
        DB::statement("CREATE UNIQUE INDEX execution_turn_one_running_chat ON execution_turn_journal (chat_id) WHERE status = 'running'");
        if (DB::getDriverName() === 'pgsql') {
            DB::statement("ALTER TABLE execution_turn_journal ADD CONSTRAINT execution_turn_journal_status CHECK (status IN ('running','completed','failed','cancelled'))");
        }
    }

    public function down(): void
    {
        Schema::dropIfExists('execution_turn_journal');
        Schema::table('ai_invocations', function (Blueprint $table): void {
            $table->dropIndex('ai_invocations_owner_lease');
            $table->dropColumn(['owner_token', 'lease_expires_at']);
        });
    }
};
