<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('teams', function (Blueprint $table) {
            $table->string('id', 31)->primary();
            $table->string('user_id', 30);
            $table->string('name');
            $table->text('description')->nullable();
            $table->string('orchestrator_id', 30);
            $table->timestamps();

            $table->unique(['id', 'user_id']);
            $table->unique(['user_id', 'name']);
            $table->index(['user_id', 'created_at', 'id']);
            $table->foreign('user_id')
                ->references('id')
                ->on('users')
                ->cascadeOnDelete();
            $table->foreign(['orchestrator_id', 'user_id'])
                ->references(['id', 'user_id'])
                ->on('agent_definitions')
                ->cascadeOnDelete();
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('teams');
    }
};
