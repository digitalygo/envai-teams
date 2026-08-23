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
        Schema::create('models_defaults', function (Blueprint $table) {
            $table->string('role')->primary();
            $table->string('model_id', 255);
            $table->timestamps();

            $table->foreign('model_id')
                ->references('id')
                ->on('models')
                ->restrictOnDelete();
        });

        DB::table('models_defaults')->insert([
            [
                'role' => 'orchestrator',
                'model_id' => 'deepseek/deepseek-v4-pro-0813',
                'created_at' => now(),
                'updated_at' => now(),
            ],
            [
                'role' => 'subagent',
                'model_id' => 'deepseek/deepseek-v4-pro-0813',
                'created_at' => now(),
                'updated_at' => now(),
            ],
        ]);
    }

    public function down(): void
    {
        Schema::dropIfExists('models_defaults');
    }
};
