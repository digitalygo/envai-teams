<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('completions', function (Blueprint $table): void {
            $table->dropUnique(['id', 'user_id']);
            $table->dropIndex(['user_id']);
        });

        Schema::table('completions', function (Blueprint $table): void {
            $table->renameColumn('user_id', 'created_by_user_id');
        });

        Schema::table('completions', function (Blueprint $table): void {
            $table->string('created_by_user_id', 30)->nullable()->change();
            $table->string('project_id', 30)->nullable();
            $table->string('api_key_id', 30)->nullable();
            $table->index(['project_id', 'created_at', 'id']);
            $table->index(['project_id', 'api_key_id']);
            $table->index('created_by_user_id');
            $table->foreign(['workspace_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('workspaces')
                ->restrictOnDelete();
            $table->foreign(['chat_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('chats')
                ->restrictOnDelete();
            $table->foreign(['team_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('teams')
                ->restrictOnDelete();
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
            $table->foreign('created_by_user_id')->references('id')->on('users')->nullOnDelete();
        });

        Schema::table('execution_turn_journal', function (Blueprint $table): void {
            $table->renameColumn('user_id', 'actor_user_id');
        });

        Schema::table('execution_turn_journal', function (Blueprint $table): void {
            $table->string('actor_user_id', 40)->nullable()->change();
            $table->string('project_id', 30)->nullable();
            $table->string('api_key_id', 30)->nullable();
            $table->index(['project_id', 'api_key_id']);
            $table->foreign(['workspace_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('workspaces')
                ->restrictOnDelete();
            $table->foreign(['chat_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('chats')
                ->restrictOnDelete();
            $table->foreign(['team_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('teams')
                ->restrictOnDelete();
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
            $table->foreign('actor_user_id')->references('id')->on('users')->nullOnDelete();
        });

        Schema::table('ai_usage_scopes', function (Blueprint $table): void {
            $table->renameColumn('user_id', 'actor_user_id');
        });

        Schema::table('ai_usage_scopes', function (Blueprint $table): void {
            $table->string('actor_user_id', 40)->nullable()->change();
            $table->string('project_id', 30)->nullable();
            $table->string('api_key_id', 30)->nullable();
            $table->index(['project_id', 'api_key_id']);
            $table->foreign(['workspace_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('workspaces')
                ->restrictOnDelete();
            $table->foreign(['chat_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('chats')
                ->restrictOnDelete();
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
            $table->foreign('actor_user_id')->references('id')->on('users')->nullOnDelete();
        });

        Schema::table('ai_invocations', function (Blueprint $table): void {
            $table->renameColumn('user_id', 'actor_user_id');
        });

        Schema::table('ai_invocations', function (Blueprint $table): void {
            $table->string('actor_user_id', 40)->nullable()->change();
            $table->string('project_id', 30)->nullable();
            $table->string('api_key_id', 30)->nullable();
            $table->index(['project_id', 'api_key_id']);
            $table->foreign(['workspace_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('workspaces')
                ->restrictOnDelete();
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
            $table->foreign('actor_user_id')->references('id')->on('users')->nullOnDelete();
        });

        Schema::table('wiki_operations', function (Blueprint $table): void {
            $table->renameColumn('user_id', 'actor_user_id');
        });

        Schema::table('wiki_operations', function (Blueprint $table): void {
            $table->string('actor_user_id', 40)->nullable()->change();
            $table->string('project_id', 30)->nullable();
            $table->string('api_key_id', 30)->nullable();
            $table->index(['project_id', 'api_key_id']);
            $table->foreign(['workspace_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('workspaces')
                ->restrictOnDelete();
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
            $table->foreign('actor_user_id')->references('id')->on('users')->nullOnDelete();
        });

        Schema::table('wiki_sources', function (Blueprint $table): void {
            $table->renameColumn('user_id', 'created_by_user_id');
        });

        Schema::table('wiki_sources', function (Blueprint $table): void {
            $table->string('created_by_user_id', 40)->nullable()->change();
            $table->string('project_id', 30)->nullable();
            $table->string('api_key_id', 30)->nullable();
            $table->index(['project_id', 'api_key_id']);
            $table->foreign(['workspace_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('workspaces')
                ->restrictOnDelete();
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
            $table->foreign('created_by_user_id')->references('id')->on('users')->nullOnDelete();
        });

        foreach (['wiki_upload_intents', 'wiki_categories', 'wiki_artifacts', 'wiki_mutation_intents'] as $table) {
            Schema::table($table, function (Blueprint $table): void {
                $table->renameColumn('user_id', 'created_by_user_id');
            });

            Schema::table($table, function (Blueprint $table): void {
                $table->string('created_by_user_id', 40)->nullable()->change();
                $table->foreign('created_by_user_id')->references('id')->on('users')->nullOnDelete();
            });
        }

        Schema::table('chat_message_inputs', function (Blueprint $table): void {
            $table->renameColumn('user_id', 'actor_user_id');
        });

        Schema::table('chat_message_inputs', function (Blueprint $table): void {
            $table->string('actor_user_id', 40)->nullable()->change();
            $table->string('project_id', 30)->nullable();
            $table->string('api_key_id', 30)->nullable();
            $table->index(['project_id', 'api_key_id']);
            $table->foreign(['chat_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('chats')
                ->restrictOnDelete();
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
            $table->foreign('actor_user_id')->references('id')->on('users')->nullOnDelete();
        });

        Schema::table('chat_contexts', function (Blueprint $table): void {
            $table->string('project_id', 30)->nullable();
            $table->index(['project_id', 'workspace_id', 'chat_id']);
            $table->foreign(['workspace_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('workspaces')
                ->restrictOnDelete();
            $table->foreign(['chat_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('chats')
                ->cascadeOnDelete();
        });

        Schema::table('chat_events', function (Blueprint $table): void {
            $table->string('project_id', 30)->nullable();
            $table->string('api_key_id', 30)->nullable();
            $table->string('actor_api_key_id', 30)->nullable();
            $table->index(['project_id', 'chat_id', 'seq']);
            $table->foreign(['chat_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('chats')
                ->cascadeOnDelete();
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
            $table->foreign(['actor_api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
        });
    }

    public function down(): void
    {
        Schema::table('chat_events', function (Blueprint $table): void {
            $table->dropForeign(['chat_id', 'project_id']);
            $table->dropForeign(['api_key_id', 'project_id']);
            $table->dropForeign(['actor_api_key_id', 'project_id']);
            $table->dropIndex(['project_id', 'chat_id', 'seq']);
            $table->dropColumn(['project_id', 'api_key_id', 'actor_api_key_id']);
        });

        Schema::table('chat_contexts', function (Blueprint $table): void {
            $table->dropForeign(['workspace_id', 'project_id']);
            $table->dropForeign(['chat_id', 'project_id']);
            $table->dropIndex(['project_id', 'workspace_id', 'chat_id']);
            $table->dropColumn('project_id');
        });

        Schema::table('chat_message_inputs', function (Blueprint $table): void {
            $table->dropForeign(['chat_id', 'project_id']);
            $table->dropForeign(['api_key_id', 'project_id']);
            $table->dropForeign(['actor_user_id']);
            $table->dropIndex(['project_id', 'api_key_id']);
            $table->dropColumn(['project_id', 'api_key_id']);
        });

        Schema::table('chat_message_inputs', function (Blueprint $table): void {
            $table->renameColumn('actor_user_id', 'user_id');
        });

        Schema::table('chat_message_inputs', function (Blueprint $table): void {
            $table->string('user_id', 40)->nullable(false)->change();
        });

        foreach (['wiki_upload_intents', 'wiki_categories', 'wiki_artifacts', 'wiki_mutation_intents'] as $table) {
            Schema::table($table, function (Blueprint $table): void {
                $table->dropForeign(['created_by_user_id']);
            });

            Schema::table($table, function (Blueprint $table): void {
                $table->renameColumn('created_by_user_id', 'user_id');
            });

            Schema::table($table, function (Blueprint $table): void {
                $table->string('user_id', 40)->nullable(false)->change();
            });
        }

        Schema::table('wiki_sources', function (Blueprint $table): void {
            $table->dropForeign(['workspace_id', 'project_id']);
            $table->dropForeign(['api_key_id', 'project_id']);
            $table->dropForeign(['created_by_user_id']);
            $table->dropIndex(['project_id', 'api_key_id']);
            $table->dropColumn(['project_id', 'api_key_id']);
        });

        Schema::table('wiki_sources', function (Blueprint $table): void {
            $table->renameColumn('created_by_user_id', 'user_id');
        });

        Schema::table('wiki_sources', function (Blueprint $table): void {
            $table->string('user_id', 40)->nullable(false)->change();
        });

        Schema::table('wiki_operations', function (Blueprint $table): void {
            $table->dropForeign(['workspace_id', 'project_id']);
            $table->dropForeign(['api_key_id', 'project_id']);
            $table->dropForeign(['actor_user_id']);
            $table->dropIndex(['project_id', 'api_key_id']);
            $table->dropColumn(['project_id', 'api_key_id']);
        });

        Schema::table('wiki_operations', function (Blueprint $table): void {
            $table->renameColumn('actor_user_id', 'user_id');
        });

        Schema::table('wiki_operations', function (Blueprint $table): void {
            $table->string('user_id', 40)->nullable(false)->change();
        });

        Schema::table('ai_invocations', function (Blueprint $table): void {
            $table->dropForeign(['workspace_id', 'project_id']);
            $table->dropForeign(['api_key_id', 'project_id']);
            $table->dropForeign(['actor_user_id']);
            $table->dropIndex(['project_id', 'api_key_id']);
            $table->dropColumn(['project_id', 'api_key_id']);
        });

        Schema::table('ai_invocations', function (Blueprint $table): void {
            $table->renameColumn('actor_user_id', 'user_id');
        });

        Schema::table('ai_invocations', function (Blueprint $table): void {
            $table->string('user_id', 40)->nullable(false)->change();
        });

        Schema::table('ai_usage_scopes', function (Blueprint $table): void {
            $table->dropForeign(['workspace_id', 'project_id']);
            $table->dropForeign(['chat_id', 'project_id']);
            $table->dropForeign(['api_key_id', 'project_id']);
            $table->dropForeign(['actor_user_id']);
            $table->dropIndex(['project_id', 'api_key_id']);
            $table->dropColumn(['project_id', 'api_key_id']);
        });

        Schema::table('ai_usage_scopes', function (Blueprint $table): void {
            $table->renameColumn('actor_user_id', 'user_id');
        });

        Schema::table('ai_usage_scopes', function (Blueprint $table): void {
            $table->string('user_id', 40)->nullable(false)->change();
        });

        Schema::table('execution_turn_journal', function (Blueprint $table): void {
            $table->dropForeign(['workspace_id', 'project_id']);
            $table->dropForeign(['chat_id', 'project_id']);
            $table->dropForeign(['team_id', 'project_id']);
            $table->dropForeign(['api_key_id', 'project_id']);
            $table->dropForeign(['actor_user_id']);
            $table->dropIndex(['project_id', 'api_key_id']);
            $table->dropColumn(['project_id', 'api_key_id']);
        });

        Schema::table('execution_turn_journal', function (Blueprint $table): void {
            $table->renameColumn('actor_user_id', 'user_id');
        });

        Schema::table('execution_turn_journal', function (Blueprint $table): void {
            $table->string('user_id', 40)->nullable(false)->change();
        });

        Schema::table('completions', function (Blueprint $table): void {
            $table->dropForeign(['workspace_id', 'project_id']);
            $table->dropForeign(['chat_id', 'project_id']);
            $table->dropForeign(['team_id', 'project_id']);
            $table->dropForeign(['api_key_id', 'project_id']);
            $table->dropForeign(['created_by_user_id']);
            $table->dropIndex(['project_id', 'created_at', 'id']);
            $table->dropIndex(['project_id', 'api_key_id']);
            $table->dropIndex(['created_by_user_id']);
            $table->dropColumn(['project_id', 'api_key_id']);
        });

        Schema::table('completions', function (Blueprint $table): void {
            $table->renameColumn('created_by_user_id', 'user_id');
        });

        Schema::table('completions', function (Blueprint $table): void {
            $table->string('user_id', 30)->nullable(false)->change();
            $table->unique(['id', 'user_id']);
            $table->index('user_id');
        });
    }
};
