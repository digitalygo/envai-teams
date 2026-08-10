<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->bigInteger('price_amount_micros')->nullable()->after('expires_at');
            $table->string('price_currency', 3)->nullable()->after('price_amount_micros');
            $table->string('price_source')->nullable()->after('price_currency');
            $table->json('price_breakdown')->nullable()->after('price_source');
        });
    }

    public function down(): void
    {
        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->dropColumn(['price_amount_micros', 'price_currency', 'price_source', 'price_breakdown']);
        });
    }
};
