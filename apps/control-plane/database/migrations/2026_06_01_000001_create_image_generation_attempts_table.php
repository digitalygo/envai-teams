<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('image_generation_attempts', function (Blueprint $table) {
            $table->string('id', 30)->primary();
            $table->string('request_id', 30);
            $table->unsignedInteger('attempt_number')->default(1);
            $table->string('provider')->default('');
            $table->string('model')->default('');
            $table->string('canonical_model')->default('');
            $table->string('provider_driver')->default('');
            $table->string('model_driver')->default('');
            $table->string('callback_token')->default('');
            $table->string('provider_request_id')->nullable();
            $table->string('provider_job_id')->nullable();
            $table->string('status')->default('accepted');
            $table->json('request_payload')->nullable();
            $table->json('effective_payload')->nullable();
            $table->json('result_payload')->nullable();
            $table->json('result_files')->nullable();
            $table->json('error_payload')->nullable();
            $table->timestamp('submitted_at')->nullable();
            $table->timestamp('completed_at')->nullable();
            $table->timestamp('last_webhook_at')->nullable();
            $table->timestamp('last_polled_at')->nullable();
            $table->timestamp('next_poll_at')->nullable();
            $table->integer('latency_ms')->nullable();
            $table->decimal('routing_score', 10, 6)->nullable();
            $table->json('routing_snapshot')->nullable();
            $table->timestamp('superseded_at')->nullable();
            $table->decimal('price_amount_micros', 20, 0)->nullable();
            $table->string('price_currency')->nullable();
            $table->string('price_source')->nullable();
            $table->json('price_breakdown')->nullable();
            $table->timestamps();

            $table->index('request_id');
            $table->index('callback_token');
            $table->index('provider_job_id');
            $table->index('provider_request_id');
            $table->index('status');
            $table->index('canonical_model');
            $table->index('provider');
            $table->index('superseded_at');

            $table->foreign('request_id')
                ->references('id')
                ->on('image_generation_requests')
                ->cascadeOnDelete();
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('image_generation_attempts');
    }
};
