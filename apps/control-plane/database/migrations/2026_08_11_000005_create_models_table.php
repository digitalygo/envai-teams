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
                'id' => 'anthropic/claude-sonnet-4-5',
                'provider' => 'anthropic',
                'display_name' => 'Claude Sonnet 4.5',
                'released_at' => '2025-09-29 00:00:00',
                'deprecated_at' => '2026-09-29 00:00:00',
                'sunset_at' => null,
                'created_at' => now(),
                'updated_at' => now(),
            ],
            [
                'id' => 'openai/gpt-5-mini',
                'provider' => 'openai',
                'display_name' => 'GPT-5 Mini',
                'released_at' => '2025-10-15 00:00:00',
                'deprecated_at' => '2026-10-15 00:00:00',
                'sunset_at' => null,
                'created_at' => now(),
                'updated_at' => now(),
            ],
            [
                'id' => 'anthropic/claude-sonnet-4',
                'provider' => 'anthropic',
                'display_name' => 'Claude Sonnet 4',
                'released_at' => '2025-05-21 00:00:00',
                'deprecated_at' => '2026-05-21 00:00:00',
                'sunset_at' => '2027-05-21 00:00:00',
                'created_at' => now(),
                'updated_at' => now(),
            ],
            [
                'id' => 'openai/gpt-4o',
                'provider' => 'openai',
                'display_name' => 'GPT-4o',
                'released_at' => '2024-05-13 00:00:00',
                'deprecated_at' => '2025-05-13 00:00:00',
                'sunset_at' => '2026-06-30 00:00:00',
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
