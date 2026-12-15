<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('chat_protected_ocr_attempts', function (Blueprint $table): void {
            $table->boolean('billing_required')->default(true);
        });
    }

    public function down(): void
    {
        Schema::table('chat_protected_ocr_attempts', function (Blueprint $table): void {
            $table->dropColumn('billing_required');
        });
    }
};
