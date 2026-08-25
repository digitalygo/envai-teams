<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('workspace_tools', function (Blueprint $table) {
            $table->string('id', 30)->primary();
            $table->string('workspace_id', 30);
            $table->string('user_id', 30);
            $table->string('name');
            $table->string('kind')->default('client');
            $table->text('description')->nullable();
            $table->jsonb('parameters')->default('{}');
            $table->integer('timeout_seconds')->default(120);
            $table->timestampsTz();

            $table->unique(['workspace_id', 'name']);
            $table->index('user_id');
            $table->foreign('workspace_id')
                ->references('id')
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
        Schema::dropIfExists('workspace_tools');
    }
};
