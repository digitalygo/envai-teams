<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Support\Facades\DB;

return new class extends Migration
{
    private const AGENT_IDS = [
        'agt_01M0SEED000000000000000001',
        'agt_01M0SEED000000000000000004',
    ];

    public function up(): void
    {
        DB::table('agent_definitions')
            ->whereIn('id', self::AGENT_IDS)
            ->update([
                'permissions' => DB::raw("jsonb_set(COALESCE(permissions, '{}'::jsonb), '{generate_image}', 'true'::jsonb, true)"),
            ]);
    }

    public function down(): void
    {
        DB::table('agent_definitions')
            ->whereIn('id', self::AGENT_IDS)
            ->update([
                'permissions' => DB::raw("COALESCE(permissions, '{}'::jsonb) - 'generate_image'"),
            ]);
    }
};
