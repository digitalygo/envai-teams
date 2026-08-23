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
        Schema::create('models', function (Blueprint $table) {
            $table->string('id', 255)->primary();
            $table->string('provider');
            $table->string('display_name');
            $table->timestamp('released_at');
            $table->timestamp('deprecated_at')->nullable();
            $table->timestamp('sunset_at')->nullable();
            $table->timestamps();
        });

        DB::table('models')->insert([
            [
                'id' => 'deepseek/deepseek-v4-pro-0813',
                'provider' => 'deepseek',
                'display_name' => 'Deepseek v4 Pro 0813',
                'released_at' => '2026-08-13 00:00:00',
                'deprecated_at' => null,
                'sunset_at' => null,
                'created_at' => now(),
                'updated_at' => now(),
            ],
        ]);
    }

    public function down(): void
    {
        Schema::dropIfExists('models');
    }
};
