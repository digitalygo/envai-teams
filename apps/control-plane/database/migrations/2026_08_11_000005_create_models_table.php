<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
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
    }

    public function down(): void
    {
        Schema::dropIfExists('models');
    }
};
