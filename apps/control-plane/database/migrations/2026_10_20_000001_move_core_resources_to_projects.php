<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('api_keys', function (Blueprint $table): void {
            $table->dropForeign(['user_id']);
        });

        Schema::table('workspaces', function (Blueprint $table): void {
            $table->dropForeign(['user_id']);
        });

        Schema::table('agent_definitions', function (Blueprint $table): void {
            $table->dropForeign(['user_id']);
        });

        Schema::table('teams', function (Blueprint $table): void {
            $table->dropForeign(['user_id']);
            $table->dropForeign(['orchestrator_id', 'user_id']);
        });

        Schema::table('chats', function (Blueprint $table): void {
            $table->dropForeign(['workspace_id', 'user_id']);
            $table->dropForeign(['user_id']);
            $table->dropForeign(['team_id', 'user_id']);
        });

        Schema::table('team_agents', function (Blueprint $table): void {
            $table->dropForeign(['team_id', 'user_id']);
            $table->dropForeign(['agent_definition_id', 'user_id']);
        });

        Schema::table('completions', function (Blueprint $table): void {
            $table->dropForeign(['workspace_id', 'user_id']);
            $table->dropForeign(['workspace_id', 'chat_id', 'user_id']);
            $table->dropForeign(['team_id', 'user_id']);
            $table->dropForeign(['user_id']);
        });

        Schema::table('api_keys', function (Blueprint $table): void {
            $table->dropUnique(['id', 'user_id']);
            $table->dropIndex(['user_id', 'created_at', 'id']);
        });

        Schema::table('api_keys', function (Blueprint $table): void {
            $table->renameColumn('user_id', 'created_by_user_id');
        });

        Schema::table('api_keys', function (Blueprint $table): void {
            $table->string('created_by_user_id', 30)->nullable()->change();
            $table->string('project_id', 30)->nullable();
            $table->unique(['id', 'project_id']);
            $table->index(['project_id', 'created_at', 'id']);
            $table->index('created_by_user_id');
            $table->foreign('project_id')->references('id')->on('projects')->restrictOnDelete();
        });

        Schema::table('workspaces', function (Blueprint $table): void {
            $table->dropUnique(['id', 'user_id']);
            $table->dropIndex(['user_id', 'created_at', 'id']);
        });

        Schema::table('workspaces', function (Blueprint $table): void {
            $table->renameColumn('user_id', 'created_by_user_id');
        });

        Schema::table('workspaces', function (Blueprint $table): void {
            $table->string('created_by_user_id', 30)->nullable()->change();
            $table->string('project_id', 30)->nullable();
            $table->softDeletes();
            $table->unique(['id', 'project_id']);
            $table->index(['project_id', 'created_at', 'id']);
            $table->index('created_by_user_id');
            $table->foreign('project_id')->references('id')->on('projects')->restrictOnDelete();
        });

        Schema::table('agent_definitions', function (Blueprint $table): void {
            $table->dropUnique(['id', 'user_id']);
            $table->dropUnique(['user_id', 'name']);
            $table->dropIndex(['user_id', 'created_at', 'id']);
        });

        Schema::table('agent_definitions', function (Blueprint $table): void {
            $table->renameColumn('user_id', 'created_by_user_id');
        });

        Schema::table('agent_definitions', function (Blueprint $table): void {
            $table->string('created_by_user_id', 30)->nullable()->change();
            $table->string('project_id', 30)->nullable();
            $table->softDeletes();
            $table->unique(['id', 'project_id']);
            $table->unique(['project_id', 'name']);
            $table->index(['project_id', 'created_at', 'id']);
            $table->index('created_by_user_id');
            $table->foreign('project_id')->references('id')->on('projects')->restrictOnDelete();
        });

        Schema::table('teams', function (Blueprint $table): void {
            $table->dropUnique(['id', 'user_id']);
            $table->dropUnique(['user_id', 'name']);
            $table->dropIndex(['user_id', 'created_at', 'id']);
        });

        Schema::table('teams', function (Blueprint $table): void {
            $table->renameColumn('user_id', 'created_by_user_id');
        });

        Schema::table('teams', function (Blueprint $table): void {
            $table->string('created_by_user_id', 30)->nullable()->change();
            $table->string('project_id', 30)->nullable();
            $table->softDeletes();
            $table->unique(['id', 'project_id']);
            $table->unique(['project_id', 'name']);
            $table->index(['project_id', 'created_at', 'id']);
            $table->index('created_by_user_id');
            $table->foreign('project_id')->references('id')->on('projects')->restrictOnDelete();
            $table->foreign(['orchestrator_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('agent_definitions')
                ->restrictOnDelete();
        });

        Schema::table('chats', function (Blueprint $table): void {
            $table->dropUnique(['workspace_id', 'id', 'user_id']);
            $table->dropIndex(['user_id']);
        });

        Schema::table('chats', function (Blueprint $table): void {
            $table->renameColumn('user_id', 'created_by_user_id');
        });

        Schema::table('chats', function (Blueprint $table): void {
            $table->string('created_by_user_id', 30)->nullable()->change();
            $table->string('project_id', 30)->nullable();
            $table->softDeletes();
            $table->unique(['id', 'project_id']);
            $table->index('project_id');
            $table->index('created_by_user_id');
            $table->foreign(['workspace_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('workspaces')
                ->restrictOnDelete();
            $table->foreign(['team_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('teams')
                ->restrictOnDelete();
        });

        Schema::table('team_agents', function (Blueprint $table): void {
            $table->string('project_id', 30)->nullable();
            $table->dropColumn('user_id');
            $table->index('project_id');
            $table->foreign(['team_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('teams')
                ->restrictOnDelete();
            $table->foreign(['agent_definition_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('agent_definitions')
                ->restrictOnDelete();
        });

        Schema::table('api_keys', function (Blueprint $table): void {
            $table->foreign('created_by_user_id')->references('id')->on('users')->nullOnDelete();
        });

        Schema::table('workspaces', function (Blueprint $table): void {
            $table->foreign('created_by_user_id')->references('id')->on('users')->nullOnDelete();
        });

        Schema::table('agent_definitions', function (Blueprint $table): void {
            $table->foreign('created_by_user_id')->references('id')->on('users')->nullOnDelete();
        });

        Schema::table('teams', function (Blueprint $table): void {
            $table->foreign('created_by_user_id')->references('id')->on('users')->nullOnDelete();
        });

        Schema::table('chats', function (Blueprint $table): void {
            $table->foreign('created_by_user_id')->references('id')->on('users')->nullOnDelete();
        });
    }

    public function down(): void
    {
        Schema::table('team_agents', function (Blueprint $table): void {
            $table->dropForeign(['team_id', 'project_id']);
            $table->dropForeign(['agent_definition_id', 'project_id']);
            $table->dropIndex(['project_id']);
            $table->dropColumn('project_id');
        });

        Schema::table('team_agents', function (Blueprint $table): void {
            $table->string('user_id', 30)->nullable();
        });

        Schema::table('chats', function (Blueprint $table): void {
            $table->dropForeign(['workspace_id', 'project_id']);
            $table->dropForeign(['team_id', 'project_id']);
            $table->dropForeign(['created_by_user_id']);
            $table->dropUnique(['id', 'project_id']);
            $table->dropIndex(['project_id']);
            $table->dropIndex(['created_by_user_id']);
            $table->dropColumn(['project_id', 'deleted_at']);
        });

        Schema::table('chats', function (Blueprint $table): void {
            $table->renameColumn('created_by_user_id', 'user_id');
        });

        Schema::table('chats', function (Blueprint $table): void {
            $table->string('user_id', 30)->nullable(false)->change();
            $table->index('user_id');
            $table->unique(['workspace_id', 'id', 'user_id']);
        });

        Schema::table('teams', function (Blueprint $table): void {
            $table->dropForeign(['project_id']);
            $table->dropForeign(['orchestrator_id', 'project_id']);
            $table->dropForeign(['created_by_user_id']);
            $table->dropUnique(['id', 'project_id']);
            $table->dropUnique(['project_id', 'name']);
            $table->dropIndex(['project_id', 'created_at', 'id']);
            $table->dropIndex(['created_by_user_id']);
            $table->dropColumn(['project_id', 'deleted_at']);
        });

        Schema::table('teams', function (Blueprint $table): void {
            $table->renameColumn('created_by_user_id', 'user_id');
        });

        Schema::table('teams', function (Blueprint $table): void {
            $table->string('user_id', 30)->nullable(false)->change();
            $table->unique(['id', 'user_id']);
            $table->unique(['user_id', 'name']);
            $table->index(['user_id', 'created_at', 'id']);
        });

        Schema::table('agent_definitions', function (Blueprint $table): void {
            $table->dropForeign(['project_id']);
            $table->dropForeign(['created_by_user_id']);
            $table->dropUnique(['id', 'project_id']);
            $table->dropUnique(['project_id', 'name']);
            $table->dropIndex(['project_id', 'created_at', 'id']);
            $table->dropIndex(['created_by_user_id']);
            $table->dropColumn(['project_id', 'deleted_at']);
        });

        Schema::table('agent_definitions', function (Blueprint $table): void {
            $table->renameColumn('created_by_user_id', 'user_id');
        });

        Schema::table('agent_definitions', function (Blueprint $table): void {
            $table->string('user_id', 30)->nullable(false)->change();
            $table->unique(['id', 'user_id']);
            $table->unique(['user_id', 'name']);
            $table->index(['user_id', 'created_at', 'id']);
        });

        Schema::table('workspaces', function (Blueprint $table): void {
            $table->dropForeign(['project_id']);
            $table->dropForeign(['created_by_user_id']);
            $table->dropUnique(['id', 'project_id']);
            $table->dropIndex(['project_id', 'created_at', 'id']);
            $table->dropIndex(['created_by_user_id']);
            $table->dropColumn(['project_id', 'deleted_at']);
        });

        Schema::table('workspaces', function (Blueprint $table): void {
            $table->renameColumn('created_by_user_id', 'user_id');
        });

        Schema::table('workspaces', function (Blueprint $table): void {
            $table->string('user_id', 30)->nullable(false)->change();
            $table->unique(['id', 'user_id']);
            $table->index(['user_id', 'created_at', 'id']);
        });

        Schema::table('api_keys', function (Blueprint $table): void {
            $table->dropForeign(['project_id']);
            $table->dropForeign(['created_by_user_id']);
            $table->dropUnique(['id', 'project_id']);
            $table->dropIndex(['project_id', 'created_at', 'id']);
            $table->dropIndex(['created_by_user_id']);
            $table->dropColumn('project_id');
        });

        Schema::table('api_keys', function (Blueprint $table): void {
            $table->renameColumn('created_by_user_id', 'user_id');
        });

        Schema::table('api_keys', function (Blueprint $table): void {
            $table->string('user_id', 30)->nullable(false)->change();
            $table->unique(['id', 'user_id']);
            $table->index(['user_id', 'created_at', 'id']);
        });

        Schema::table('api_keys', function (Blueprint $table): void {
            $table->foreign('user_id')->references('id')->on('users')->cascadeOnDelete();
        });

        Schema::table('workspaces', function (Blueprint $table): void {
            $table->foreign('user_id')->references('id')->on('users')->cascadeOnDelete();
        });

        Schema::table('agent_definitions', function (Blueprint $table): void {
            $table->foreign('user_id')->references('id')->on('users')->cascadeOnDelete();
        });

        Schema::table('teams', function (Blueprint $table): void {
            $table->foreign('user_id')->references('id')->on('users')->cascadeOnDelete();
            $table->foreign(['orchestrator_id', 'user_id'])
                ->references(['id', 'user_id'])
                ->on('agent_definitions')
                ->cascadeOnDelete();
        });

        Schema::table('chats', function (Blueprint $table): void {
            $table->foreign(['workspace_id', 'user_id'])
                ->references(['id', 'user_id'])
                ->on('workspaces')
                ->cascadeOnDelete();
            $table->foreign('user_id')->references('id')->on('users')->cascadeOnDelete();
            $table->foreign(['team_id', 'user_id'])
                ->references(['id', 'user_id'])
                ->on('teams')
                ->restrictOnDelete();
        });

        Schema::table('team_agents', function (Blueprint $table): void {
            $table->foreign(['team_id', 'user_id'])
                ->references(['id', 'user_id'])
                ->on('teams')
                ->cascadeOnDelete();
            $table->foreign(['agent_definition_id', 'user_id'])
                ->references(['id', 'user_id'])
                ->on('agent_definitions')
                ->cascadeOnDelete();
        });

        Schema::table('completions', function (Blueprint $table): void {
            $table->foreign(['workspace_id', 'user_id'])
                ->references(['id', 'user_id'])
                ->on('workspaces')
                ->cascadeOnDelete();
            $table->foreign(['workspace_id', 'chat_id', 'user_id'])
                ->references(['workspace_id', 'id', 'user_id'])
                ->on('chats')
                ->cascadeOnDelete();
            $table->foreign(['team_id', 'user_id'])
                ->references(['id', 'user_id'])
                ->on('teams')
                ->restrictOnDelete();
            $table->foreign('user_id')->references('id')->on('users')->cascadeOnDelete();
        });
    }
};
