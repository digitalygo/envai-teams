<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('chats', function (Blueprint $table) {
            $table->string('id', 30)->primary();
            $table->string('workspace_id', 30);
            $table->string('user_id', 30);
            $table->string('team_id', 31)->nullable();
            $table->timestamps();

            $table->index('user_id');
            $table->index('team_id');
            $table->index(['workspace_id', 'created_at', 'id']);
            $table->unique(['workspace_id', 'id', 'user_id']);
            $table->foreign(['workspace_id', 'user_id'])
                ->references(['id', 'user_id'])
                ->on('workspaces')
                ->cascadeOnDelete();
            $table->foreign('user_id')
                ->references('id')
                ->on('users')
                ->cascadeOnDelete();
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('chats');
    }
};
