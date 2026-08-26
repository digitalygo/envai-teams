<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('signing_keys', function (Blueprint $table) {
            $table->text('execution_private_key_envelope')->nullable();
        });
    }

    public function down(): void
    {
        Schema::table('signing_keys', function (Blueprint $table) {
            $table->dropColumn('execution_private_key_envelope');
        });
    }
};
