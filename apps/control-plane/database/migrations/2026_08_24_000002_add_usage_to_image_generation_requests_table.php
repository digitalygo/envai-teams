<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->jsonb('usage')->nullable()->after('price_breakdown');
            $table->decimal('cost_usd', 16, 8)->nullable()->after('usage');
            $table->integer('duration_ms')->nullable()->after('cost_usd');
        });
    }

    public function down(): void
    {
        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->dropColumn(['duration_ms', 'cost_usd', 'usage']);
        });
    }
};
