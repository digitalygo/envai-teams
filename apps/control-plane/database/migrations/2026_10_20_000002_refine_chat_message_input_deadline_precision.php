<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('chat_message_inputs', function (Blueprint $table): void {
            $table->timestampTz('accepted_at', 6)->nullable()->change();
            $table->timestampTz('created_at', 6)->change();
        });
    }

    public function down(): void
    {
        Schema::table('chat_message_inputs', function (Blueprint $table): void {
            $table->timestampTz('accepted_at')->nullable()->change();
            $table->timestampTz('created_at')->change();
        });
    }
};
