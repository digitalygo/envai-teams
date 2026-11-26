<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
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
    }

    public function down(): void
    {
        Schema::dropIfExists('models_defaults');
    }
};
