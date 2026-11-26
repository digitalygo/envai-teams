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
        Schema::table('wiki_operation_files', function (Blueprint $table): void {
            $table->text('error_message')->nullable();
        });

        if (DB::getDriverName() === 'pgsql') {
            DB::statement('ALTER TABLE wiki_operation_files ADD CONSTRAINT wiki_operation_files_error_message_length_check CHECK (error_message IS NULL OR char_length(error_message) <= 2000)');
        }
    }

    public function down(): void
    {
        Schema::table('wiki_operation_files', function (Blueprint $table): void {
            $table->dropColumn('error_message');
        });
    }
};
