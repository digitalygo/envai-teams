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
        Schema::table('completions', function (Blueprint $table): void {
            $table->decimal('cost_usd', 16, 8)->nullable()->default(null)->change();
        });
    }

    public function down(): void
    {
        if (DB::table('completions')->whereNull('cost_usd')->exists()) {
            throw new RuntimeException('Unknown provider costs must be reconciled before restoring the legacy non-null column.');
        }
        Schema::table('completions', function (Blueprint $table): void {
            $table->decimal('cost_usd', 16, 8)->nullable(false)->default(0)->change();
        });
    }
};
