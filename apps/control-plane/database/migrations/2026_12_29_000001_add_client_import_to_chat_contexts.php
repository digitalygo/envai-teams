<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('chat_contexts', function (Blueprint $table): void {
            $table->string('client_import_digest', 64)->nullable();
            $table->string('client_import_api_key_id', 30)->nullable();
            $table->timestampTz('client_import_consumed_at')->nullable();
            $table->timestampTz('client_summary_consumed_at')->nullable();
        });
    }

    public function down(): void
    {
        Schema::table('chat_contexts', function (Blueprint $table): void {
            $table->dropColumn(['client_import_digest', 'client_import_api_key_id', 'client_import_consumed_at', 'client_summary_consumed_at']);
        });
    }
};
