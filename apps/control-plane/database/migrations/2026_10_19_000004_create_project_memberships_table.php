<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('project_memberships', function (Blueprint $table): void {
            $table->string('id', 30)->primary();
            $table->string('company_id', 30);
            $table->string('project_id', 30);
            $table->string('user_id', 30);
            $table->timestamps();

            $table->unique(['project_id', 'user_id']);
            $table->index(['company_id', 'user_id']);
            $table->foreign(['project_id', 'company_id'])
                ->references(['id', 'company_id'])
                ->on('projects')
                ->cascadeOnDelete();
            $table->foreign(['company_id', 'user_id'])
                ->references(['company_id', 'user_id'])
                ->on('company_memberships')
                ->cascadeOnDelete();
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('project_memberships');
    }
};
