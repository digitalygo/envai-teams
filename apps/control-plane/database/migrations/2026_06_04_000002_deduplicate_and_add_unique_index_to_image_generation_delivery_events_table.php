<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        DB::statement('
            DELETE FROM image_generation_delivery_events
            WHERE id NOT IN (
                SELECT id FROM (
                    SELECT DISTINCT ON (request_id, event_name) id
                    FROM image_generation_delivery_events
                    ORDER BY
                        request_id,
                        event_name,
                        CASE WHEN status = \'delivered\' THEN 0 ELSE 1 END,
                        delivered_at DESC NULLS LAST,
                        attempt_count DESC,
                        updated_at DESC
                ) AS kept
            )
        ');

        Schema::table('image_generation_delivery_events', function (Blueprint $table) {
            $table->unique(['request_id', 'event_name']);
        });
    }

    public function down(): void
    {
        Schema::table('image_generation_delivery_events', function (Blueprint $table) {
            $table->dropUnique(['request_id', 'event_name']);
        });
    }
};
