<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('project_skills', function (Blueprint $table): void {
            $table->string('id', 30)->primary();
            $table->string('project_id', 30);
            $table->string('created_by_user_id', 30)->nullable();
            $table->string('name', 64);
            $table->text('description')->nullable();
            $table->text('content');
            $table->timestampsTz();
            $table->unique(['project_id', 'name']);
            $table->index('created_by_user_id');
            $table->foreign('project_id')->references('id')->on('projects')->restrictOnDelete();
            $table->foreign('created_by_user_id')->references('id')->on('users')->nullOnDelete();
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('project_skills');
    }
};
