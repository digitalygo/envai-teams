<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('image_generation_requests', function (Blueprint $table) {
            $table->string('current_attempt_id', 30)->nullable()->after('callback_token');
            $table->json('allowed_providers')->nullable()->after('provider');
            $table->string('routing_strategy')->nullable()->after('model_driver');
            $table->decimal('routing_score', 10, 6)->nullable()->after('routing_strategy');
            $table->json('routing_snapshot')->nullable()->after('routing_score');

            $table->index('current_attempt_id');
        });
    }

    public function down(): void
    {
        Schema::table('image_generation_requests', function (Blueprint $table) {
            $table->dropIndex(['current_attempt_id']);
            $table->dropColumn([
                'current_attempt_id',
                'allowed_providers',
                'routing_strategy',
                'routing_score',
                'routing_snapshot',
            ]);
        });
    }
};
