<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->timestamp('expires_at')->nullable()->index()->after('completed_at');
        });
    }

    public function down(): void
    {
        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->dropIndex(['expires_at']);
            $table->dropColumn('expires_at');
        });
    }
};
