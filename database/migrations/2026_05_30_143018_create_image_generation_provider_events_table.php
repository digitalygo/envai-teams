<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('image_generation_provider_events', function (Blueprint $table) {
            $table->string('id', 30)->primary();
            $table->string('request_id', 30)->nullable();
            $table->string('provider')->default('');
            $table->string('provider_event_id')->nullable();
            $table->string('provider_job_id')->nullable();
            $table->string('event_kind')->default('webhook');
            $table->string('payload_hash')->default('');
            $table->json('payload')->nullable();
            $table->timestamp('processed_at')->nullable();
            $table->string('status')->default('accepted');
            $table->timestamps();

            $table->index('request_id');
            $table->index('provider_event_id');
            $table->index('payload_hash');
            $table->index('status');
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('image_generation_provider_events');
    }
};
