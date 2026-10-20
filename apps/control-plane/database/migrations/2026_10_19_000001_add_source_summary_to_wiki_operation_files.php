<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('wiki_operation_files', function (Blueprint $table): void {
            $table->jsonb('source_summary')->nullable();
        });
    }

    public function down(): void
    {
        Schema::table('wiki_operation_files', function (Blueprint $table): void {
            $table->dropColumn('source_summary');
        });
    }
};
