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
        Schema::table('media_storage_objects', function (Blueprint $table): void {
            $table->string('send_state', 16)->nullable();
        });

        Schema::create('media_writer_epochs', function (Blueprint $table): void {
            $table->string('project_id', 30)->primary();
            $table->foreign('project_id')->references('id')->on('projects')->restrictOnDelete()->restrictOnUpdate();
            $table->boolean('covered_from_birth');
        });

        Schema::create('pending_media_removals', function (Blueprint $table): void {
            $table->string('media_storage_object_id', 30)->primary();
            $table->string('project_id', 30);
            $table->foreign('media_storage_object_id')->references('id')->on('media_storage_objects')->restrictOnDelete()->restrictOnUpdate();
            $table->foreign('project_id')->references('id')->on('projects')->restrictOnDelete()->restrictOnUpdate();
            $table->index(['project_id', 'media_storage_object_id'], 'pending_media_removals_project_index');
        });
    }

    public function down(): void
    {
        DB::statement('LOCK TABLE media_writer_epochs, pending_media_removals, media_storage_objects IN ACCESS EXCLUSIVE MODE');
        if (DB::table('media_writer_epochs')->exists() || DB::table('pending_media_removals')->exists()
            || DB::table('media_storage_objects')->whereNotNull('send_state')->exists()) {
            throw new RuntimeException('Media removal protocol is in use.');
        }

        Schema::drop('pending_media_removals');
        Schema::drop('media_writer_epochs');
        Schema::table('media_storage_objects', fn (Blueprint $table) => $table->dropColumn('send_state'));
    }
};
