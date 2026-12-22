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
        DB::transaction(function (): void {
            $this->assertNoLegacyRows('PII dictionary project-tenancy preflight failed and no schema was changed');

            Schema::table('pii_dictionary_scopes', function (Blueprint $table): void {
                $table->dropForeign(['chat_id']);
                $table->dropForeign(['user_id']);
                $table->dropForeign(['workspace_id']);
                $table->dropColumn('user_id');
            });

            Schema::table('pii_dictionary_scopes', function (Blueprint $table): void {
                $table->string('project_id', 30);
                $table->index(['project_id', 'workspace_id', 'chat_id']);
                $table->foreign(['workspace_id', 'project_id'], 'pii_dictionary_scopes_workspace_project_foreign')
                    ->references(['id', 'project_id'])
                    ->on('workspaces')
                    ->cascadeOnDelete();
                $table->foreign(['chat_id', 'workspace_id', 'project_id'], 'pii_dictionary_scopes_chat_workspace_project_foreign')
                    ->references(['id', 'workspace_id', 'project_id'])
                    ->on('chats')
                    ->cascadeOnDelete();
            });

            Schema::table('pii_dictionary_turns', function (Blueprint $table): void {
                $table->dropForeign(['chat_id']);
                $table->dropForeign(['user_id']);
                $table->dropForeign(['workspace_id']);
                $table->dropColumn('user_id');
            });

            Schema::table('pii_dictionary_turns', function (Blueprint $table): void {
                $table->string('project_id', 30);
                $table->string('api_key_id', 30);
                $table->index(['project_id', 'api_key_id']);
                $table->foreign(['workspace_id', 'project_id'], 'pii_dictionary_turns_workspace_project_foreign')
                    ->references(['id', 'project_id'])
                    ->on('workspaces')
                    ->cascadeOnDelete();
                $table->foreign(['chat_id', 'workspace_id', 'project_id'], 'pii_dictionary_turns_chat_workspace_project_foreign')
                    ->references(['id', 'workspace_id', 'project_id'])
                    ->on('chats')
                    ->cascadeOnDelete();
                $table->foreign(['api_key_id', 'project_id'], 'pii_dictionary_turns_api_key_project_foreign')
                    ->references(['id', 'project_id'])
                    ->on('api_keys')
                    ->restrictOnDelete();
            });
        });
    }

    public function down(): void
    {
        DB::transaction(function (): void {
            $this->assertNoLegacyRows('PII dictionary project-tenancy rollback preflight failed and no schema was changed');

            Schema::table('pii_dictionary_turns', function (Blueprint $table): void {
                $table->dropForeign('pii_dictionary_turns_api_key_project_foreign');
                $table->dropForeign('pii_dictionary_turns_chat_workspace_project_foreign');
                $table->dropForeign('pii_dictionary_turns_workspace_project_foreign');
                $table->dropIndex(['project_id', 'api_key_id']);
                $table->dropColumn(['project_id', 'api_key_id']);
            });

            Schema::table('pii_dictionary_turns', function (Blueprint $table): void {
                $table->string('user_id', 40);
                $table->foreign('chat_id')->references('id')->on('chats')->cascadeOnDelete();
                $table->foreign('user_id')->references('id')->on('users')->cascadeOnDelete();
                $table->foreign('workspace_id')->references('id')->on('workspaces')->cascadeOnDelete();
            });

            Schema::table('pii_dictionary_scopes', function (Blueprint $table): void {
                $table->dropForeign('pii_dictionary_scopes_chat_workspace_project_foreign');
                $table->dropForeign('pii_dictionary_scopes_workspace_project_foreign');
                $table->dropIndex(['project_id', 'workspace_id', 'chat_id']);
                $table->dropColumn('project_id');
            });

            Schema::table('pii_dictionary_scopes', function (Blueprint $table): void {
                $table->string('user_id', 40);
                $table->foreign('chat_id')->references('id')->on('chats')->cascadeOnDelete();
                $table->foreign('user_id')->references('id')->on('users')->cascadeOnDelete();
                $table->foreign('workspace_id')->references('id')->on('workspaces')->cascadeOnDelete();
            });
        });
    }

    private function assertNoLegacyRows(string $message): void
    {
        $scopeCount = DB::table('pii_dictionary_scopes')->count();
        $turnCount = DB::table('pii_dictionary_turns')->count();

        if ($scopeCount > 0 || $turnCount > 0) {
            throw new RuntimeException(
                sprintf(
                    '%s: pii_dictionary_scopes has %d row(s), pii_dictionary_turns has %d row(s).',
                    $message,
                    $scopeCount,
                    $turnCount,
                ),
            );
        }
    }
};
