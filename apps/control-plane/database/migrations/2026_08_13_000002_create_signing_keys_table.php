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
        Schema::create('signing_keys', function (Blueprint $table) {
            $table->string('id', 30)->primary();
            $table->string('algorithm')->default('EdDSA');
            $table->text('public_key');
            $table->text('private_key');
            $table->boolean('is_active')->default(false);
            $table->timestampTz('activated_at')->nullable();
            $table->timestamps();
        });

        DB::statement('create unique index signing_keys_active_unique on signing_keys (is_active) where is_active = true');
    }

    public function down(): void
    {
        Schema::table('signing_keys', function (Blueprint $table) {
            $table->dropIndex('signing_keys_active_unique');
        });

        Schema::dropIfExists('signing_keys');
    }
};
