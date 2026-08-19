<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('completions', function (Blueprint $table) {
            $table->string('id', 31)->primary();
            $table->string('workspace_id', 30);
            $table->string('chat_id', 30);
            $table->string('team_id', 31);
            $table->string('user_id', 30);
            $table->string('model_orchestrator')->nullable();
            $table->jsonb('models_subagents')->default('[]');
            $table->timestamp('started_at');
            $table->timestamp('finished_at')->nullable();
            $table->integer('duration_ms')->nullable();
            $table->jsonb('usage')->default('{}');
            $table->decimal('cost_usd', 16, 8)->default(0);
            $table->string('status');
            $table->string('finish_reason')->nullable();
            $table->string('content_hash')->nullable();
            $table->timestamps();

            $table->index('user_id');
            $table->index('team_id');
            $table->index('status');
            $table->index(['workspace_id', 'chat_id', 'started_at', 'id']);
            $table->unique(['id', 'user_id']);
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
            $table->foreign('user_id')
                ->references('id')
                ->on('users')
                ->cascadeOnDelete();
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('completions');
    }
};
