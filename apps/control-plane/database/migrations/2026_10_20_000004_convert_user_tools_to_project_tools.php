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
        Schema::table('user_tools', function (Blueprint $table): void {
            $table->dropUnique(['user_id', 'name']);
        });

        DB::statement('ALTER TABLE user_tools DROP CONSTRAINT workspace_tools_user_id_foreign');

        Schema::rename('user_tools', 'project_tools');

        Schema::table('project_tools', function (Blueprint $table): void {
            $table->renameColumn('user_id', 'created_by_user_id');
        });

        Schema::table('project_tools', function (Blueprint $table): void {
            $table->string('created_by_user_id', 30)->nullable()->change();
            $table->string('project_id', 30)->nullable();
            $table->softDeletes();
            $table->unique(['project_id', 'name']);
            $table->index(['project_id', 'created_at', 'id']);
            $table->index('created_by_user_id');
            $table->foreign('project_id')->references('id')->on('projects')->restrictOnDelete();
            $table->foreign('created_by_user_id')->references('id')->on('users')->nullOnDelete();
        });
    }

    public function down(): void
    {
        Schema::table('project_tools', function (Blueprint $table): void {
            $table->dropForeign(['project_id']);
            $table->dropForeign(['created_by_user_id']);
            $table->dropUnique(['project_id', 'name']);
            $table->dropIndex(['project_id', 'created_at', 'id']);
            $table->dropIndex(['created_by_user_id']);
            $table->dropColumn(['project_id', 'deleted_at']);
        });

        Schema::table('project_tools', function (Blueprint $table): void {
            $table->renameColumn('created_by_user_id', 'user_id');
        });

        Schema::rename('project_tools', 'user_tools');

        Schema::table('user_tools', function (Blueprint $table): void {
            $table->string('user_id', 30)->nullable(false)->change();
            $table->unique(['user_id', 'name']);
            $table->foreign('user_id')->references('id')->on('users')->cascadeOnDelete();
        });

        DB::statement('ALTER TABLE user_tools RENAME CONSTRAINT user_tools_user_id_foreign TO workspace_tools_user_id_foreign');
    }
};
