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
        Schema::table('execution_turn_journal', function (Blueprint $table): void {
            $table->string('execution_kind', 20)->default('turn');
        });
        DB::statement('DROP INDEX execution_turn_one_running_chat');
        DB::statement("CREATE UNIQUE INDEX execution_turn_one_running_chat ON execution_turn_journal (chat_id) WHERE status = 'running' AND execution_kind = 'turn'");
        if (DB::getDriverName() === 'pgsql') {
            DB::statement("ALTER TABLE execution_turn_journal ADD CONSTRAINT execution_journal_kind CHECK (execution_kind IN ('turn','task'))");
        }
    }

    public function down(): void
    {
        if (DB::table('execution_turn_journal')->select('chat_id')->where('status', 'running')->groupBy('chat_id')->havingRaw('COUNT(*) > 1')->exists()) {
            throw new RuntimeException('Cannot roll back detached task journal while a chat has multiple running executions. Drain tasks first.');
        }
        DB::statement('DROP INDEX execution_turn_one_running_chat');
        DB::statement("CREATE UNIQUE INDEX execution_turn_one_running_chat ON execution_turn_journal (chat_id) WHERE status = 'running'");
        if (DB::getDriverName() === 'pgsql') {
            DB::statement('ALTER TABLE execution_turn_journal DROP CONSTRAINT execution_journal_kind');
        }
        Schema::table('execution_turn_journal', function (Blueprint $table): void {
            $table->dropColumn('execution_kind');
        });
    }
};
