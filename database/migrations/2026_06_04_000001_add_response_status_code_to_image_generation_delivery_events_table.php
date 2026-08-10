<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('image_generation_delivery_events', function (Blueprint $table) {
            $table->integer('response_status_code')->nullable()->after('status');
        });
    }

    public function down(): void
    {
        Schema::table('image_generation_delivery_events', function (Blueprint $table) {
            $table->dropColumn('response_status_code');
        });
    }
};
