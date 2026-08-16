<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('agent_definitions', function (Blueprint $table) {
            $table->string('id', 30)->primary();
            $table->string('user_id', 30);
            $table->string('name');
            $table->text('description')->nullable();
            $table->text('system_prompt');
            $table->string('model')->nullable();
            $table->string('mode')->default('subagent');
            $table->jsonb('tools_enabled')->default('[]');
            $table->jsonb('external_tools_enabled')->default('[]');
            $table->jsonb('permissions')->default('{}');
            $table->boolean('can_write_knowledge')->default(false);
            $table->boolean('can_write_skills')->default(false);
            $table->jsonb('config')->default('{}');
            $table->timestamps();

            $table->unique(['id', 'user_id']);
            $table->unique(['user_id', 'name']);
            $table->index(['user_id', 'created_at', 'id']);
            $table->foreign('user_id')
                ->references('id')
                ->on('users')
                ->cascadeOnDelete();
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('agent_definitions');
    }
};
