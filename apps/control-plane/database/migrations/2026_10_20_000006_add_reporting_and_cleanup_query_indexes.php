<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('ai_invocations', function (Blueprint $table): void {
            $table->index(['project_id', 'started_at', 'id'], 'ai_invocations_project_started_index');
        });

        Schema::table('completions', function (Blueprint $table): void {
            $table->index(['project_id', 'started_at', 'id'], 'completions_project_started_index');
        });

        Schema::table('chat_events', function (Blueprint $table): void {
            $table->index(['project_id', 'ts', 'id'], 'chat_events_project_ts_id_index');
        });

        Schema::table('chat_attachments', function (Blueprint $table): void {
            $table->index(['workspace_id', 'chat_id'], 'chat_attachments_workspace_chat_index');
        });

        Schema::table('content_cleanup_intents', function (Blueprint $table): void {
            $table->index(
                ['kind', 'company_id', 'project_id', 'workspace_id', 'chat_id'],
                'cleanup_intents_scope_index',
            );
        });
    }

    public function down(): void
    {
        Schema::table('content_cleanup_intents', function (Blueprint $table): void {
            $table->dropIndex('cleanup_intents_scope_index');
        });

        Schema::table('chat_attachments', function (Blueprint $table): void {
            $table->dropIndex('chat_attachments_workspace_chat_index');
        });

        Schema::table('chat_events', function (Blueprint $table): void {
            $table->dropIndex('chat_events_project_ts_id_index');
        });

        Schema::table('completions', function (Blueprint $table): void {
            $table->dropIndex('completions_project_started_index');
        });

        Schema::table('ai_invocations', function (Blueprint $table): void {
            $table->dropIndex('ai_invocations_project_started_index');
        });
    }
};
