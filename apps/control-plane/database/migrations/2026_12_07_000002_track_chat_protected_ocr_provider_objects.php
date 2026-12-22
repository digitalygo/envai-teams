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
        Schema::create('chat_protected_ocr_provider_objects', function (Blueprint $table): void {
            $table->string('attempt_id', 32)->primary();
            $table->string('storage_disk');
            $table->string('storage_key');
            $table->timestampTz('expires_at');
        });
    }

    public function down(): void
    {
        if (Schema::hasTable('chat_protected_ocr_provider_objects') && DB::table('chat_protected_ocr_provider_objects')->exists()) {
            throw new RuntimeException('Cannot remove active protected OCR provider object cleanup records.');
        }
        Schema::dropIfExists('chat_protected_ocr_provider_objects');
    }
};
