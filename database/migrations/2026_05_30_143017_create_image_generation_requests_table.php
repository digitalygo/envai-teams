<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('image_generation_requests', function (Blueprint $table) {
            $table->string('id', 30)->primary();
            $table->string('status')->default('accepted');
            $table->string('provider')->default('');
            $table->string('model')->default('');
            $table->string('provider_driver')->default('');
            $table->string('model_driver')->default('');
            $table->string('provider_request_id')->nullable();
            $table->string('provider_job_id')->nullable();
            $table->string('webhook_url')->default('');
            $table->string('callback_token')->default('');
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
            $table->timestamps();

            $table->index('callback_token');
            $table->index('provider_job_id');
            $table->index('provider_request_id');
            $table->index('status');
            $table->index('model');
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('image_generation_requests');
    }
};
