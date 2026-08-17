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
        // team_id is now mandatory: a chat without an assigned team cannot be
        // executed, and there is no platform default team to backfill to.
        // Drop the now-meaningless teamless chats before tightening the
        // column; the composite foreign key added earlier already scopes
        // team_id to the owner's teams.
        DB::table('chats')->whereNull('team_id')->delete();

        Schema::table('chats', function (Blueprint $table) {
            $table->string('team_id', 31)->nullable(false)->change();
        });
    }

    public function down(): void
    {
        Schema::table('chats', function (Blueprint $table) {
            $table->string('team_id', 31)->nullable()->change();
        });
    }
};
