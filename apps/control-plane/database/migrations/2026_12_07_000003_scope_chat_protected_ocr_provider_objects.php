<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('chat_protected_ocr_provider_objects', function (Blueprint $table): void {
            $table->string('project_id', 30)->storedAs("split_part(storage_key, '/', 2)");
            $table->string('workspace_id', 40)->storedAs("split_part(storage_key, '/', 3)");
            $table->string('chat_id', 40)->storedAs("split_part(storage_key, '/', 4)");
            $table->index(['project_id', 'workspace_id', 'chat_id'], 'chat_protected_ocr_provider_objects_parent');
        });
    }

    public function down(): void
    {
        Schema::table('chat_protected_ocr_provider_objects', function (Blueprint $table): void {
            $table->dropIndex('chat_protected_ocr_provider_objects_parent');
            $table->dropColumn(['project_id', 'workspace_id', 'chat_id']);
        });
    }
};
