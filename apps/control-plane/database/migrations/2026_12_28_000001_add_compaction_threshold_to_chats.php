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
        Schema::table('chats', function (Blueprint $table): void {
            $table->double('compaction_threshold')->nullable();
        });

        DB::statement('ALTER TABLE chats ADD CONSTRAINT chats_compaction_threshold_range CHECK (compaction_threshold > 0 AND compaction_threshold <= 1)');
    }

    public function down(): void
    {
        DB::statement('ALTER TABLE chats DROP CONSTRAINT chats_compaction_threshold_range');

        Schema::table('chats', function (Blueprint $table): void {
            $table->dropColumn('compaction_threshold');
        });
    }
};
