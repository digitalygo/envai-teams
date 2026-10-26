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
            $table->string('idempotency_key_hash', 64)->nullable();
            $table->unique(['project_id', 'idempotency_key_hash'], 'image_generation_idempotency_unique');
        });
    }

    public function down(): void
    {
        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->dropUnique('image_generation_idempotency_unique');
            $table->dropColumn('idempotency_key_hash');
        });
    }
};
