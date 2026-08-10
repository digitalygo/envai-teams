<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('image_generation_delivery_events', function (Blueprint $table) {
            $table->string('id', 30)->primary();
            $table->string('request_id', 30)->default('');
            $table->string('event_name')->default('');
            $table->string('target_url')->default('');
            $table->json('payload')->nullable();
            $table->integer('attempt_count')->default(0);
            $table->timestamp('last_attempt_at')->nullable();
            $table->timestamp('delivered_at')->nullable();
            $table->string('status')->default('pending');
            $table->timestamps();

            $table->index('request_id');
            $table->index('status');
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('image_generation_delivery_events');
    }
};
