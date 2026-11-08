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
        $this->refuseUnexpectedLegacyChatCronTables();

        Schema::create('chat_crons', function (Blueprint $table): void {
            $table->string('id', 31)->primary();
            $table->string('project_id', 30);
            $table->string('api_key_id', 30);
            $table->string('workspace_id', 30);
            $table->string('origin_chat_id', 30);
            $table->string('team_id', 31);
            $table->string('mode')->default('same_chat');
            $table->text('prompt');
            $table->unsignedInteger('interval_minutes')->nullable();
            $table->string('daily_at', 5)->nullable();
            $table->string('timezone')->nullable();
            $table->timestampTz('start_at')->nullable();
            $table->unsignedInteger('repeat_count')->nullable();
            $table->timestampTz('until')->nullable();
            $table->string('status')->default('active');
            $table->unsignedInteger('scheduled_count')->default(0);
            $table->unsignedInteger('delivery_count')->default(0);
            $table->timestampTz('next_due_at')->nullable();
            $table->timestampTz('max_until');
            $table->string('turn_id')->nullable();
            $table->string('call_id')->nullable();
            $table->timestamps();

            $table->unique(['id', 'project_id', 'api_key_id']);
            $table->unique(['origin_chat_id', 'turn_id', 'call_id']);
            $table->index(['origin_chat_id', 'status']);
            $table->index(['status', 'next_due_at']);
            $table->index(['workspace_id', 'created_at', 'id']);

            $table->foreign('project_id')
                ->references('id')
                ->on('projects')
                ->restrictOnDelete();
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
            $table->foreign(['workspace_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('workspaces')
                ->restrictOnDelete();
            $table->foreign(['origin_chat_id', 'workspace_id', 'project_id'])
                ->references(['id', 'workspace_id', 'project_id'])
                ->on('chats')
                ->restrictOnDelete();
            $table->foreign(['team_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('teams')
                ->restrictOnDelete();
        });

        Schema::create('chat_cron_occurrences', function (Blueprint $table): void {
            $table->string('id', 30)->primary();
            $table->string('cron_id', 31);
            $table->string('project_id', 30);
            $table->string('api_key_id', 30);
            $table->string('execution_api_key_id', 30)->nullable();
            $table->timestampTz('scheduled_at');
            $table->text('prompt')->nullable();
            $table->jsonb('settings')->default('{}');
            $table->string('status')->default('pending');
            $table->unsignedInteger('attempts')->default(0);
            $table->string('lease_token')->nullable();
            $table->timestampTz('lease_expires_at')->nullable();
            $table->timestampTz('retry_at')->nullable();
            $table->string('destination_chat_id', 30)->nullable();
            $table->string('turn_id')->nullable();
            $table->string('dispatch_mode')->nullable();
            $table->string('last_error_code')->nullable();
            $table->timestamps();

            $table->unique(['cron_id', 'scheduled_at']);
            $table->index(['cron_id', 'status']);
            $table->index(['status', 'retry_at']);
            $table->index(['status', 'scheduled_at']);

            $table->foreign(['cron_id', 'project_id', 'api_key_id'])
                ->references(['id', 'project_id', 'api_key_id'])
                ->on('chat_crons')
                ->cascadeOnDelete();
            $table->foreign(['destination_chat_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('chats')
                ->cascadeOnDelete();
            $table->foreign(['execution_api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
        });

        Schema::create('chat_cron_guards', function (Blueprint $table): void {
            $table->string('id', 30)->primary();
            $table->string('cron_id', 31);
            $table->string('protected_chat_id', 30);
            $table->timestamps();

            $table->unique(['cron_id', 'protected_chat_id']);
            $table->index('protected_chat_id');

            $table->foreign('cron_id')
                ->references('id')
                ->on('chat_crons')
                ->restrictOnDelete();
            $table->foreign('protected_chat_id')
                ->references('id')
                ->on('chats')
                ->restrictOnDelete();
        });

        DB::unprepared(<<<'SQL'
            CREATE OR REPLACE FUNCTION chat_crons_immutable_envelope() RETURNS trigger AS $$
            BEGIN
                IF NEW.created_at IS DISTINCT FROM OLD.created_at
                    OR NEW.max_until IS DISTINCT FROM OLD.max_until
                    OR NEW.project_id IS DISTINCT FROM OLD.project_id
                    OR NEW.api_key_id IS DISTINCT FROM OLD.api_key_id
                    OR NEW.workspace_id IS DISTINCT FROM OLD.workspace_id
                    OR NEW.origin_chat_id IS DISTINCT FROM OLD.origin_chat_id
                    OR NEW.team_id IS DISTINCT FROM OLD.team_id
                THEN
                    RAISE EXCEPTION 'chat_crons ownership and max_until are immutable'
                        USING ERRCODE = 'restrict_violation';
                END IF;

                IF NEW.scheduled_count < OLD.scheduled_count OR NEW.delivery_count < OLD.delivery_count THEN
                    RAISE EXCEPTION 'chat_crons counters cannot decrease'
                        USING ERRCODE = 'restrict_violation';
                END IF;

                RETURN NEW;
            END;
            $$ LANGUAGE plpgsql;

            CREATE TRIGGER chat_crons_immutable_envelope
                BEFORE UPDATE ON chat_crons
                FOR EACH ROW
                EXECUTE FUNCTION chat_crons_immutable_envelope();

            CREATE OR REPLACE FUNCTION chat_cron_occurrences_immutable_snapshot() RETURNS trigger AS $$
            BEGIN
                IF NEW.cron_id IS DISTINCT FROM OLD.cron_id
                    OR NEW.project_id IS DISTINCT FROM OLD.project_id
                    OR NEW.api_key_id IS DISTINCT FROM OLD.api_key_id
                    OR NEW.scheduled_at IS DISTINCT FROM OLD.scheduled_at
                    OR NEW.settings IS DISTINCT FROM OLD.settings
                THEN
                    RAISE EXCEPTION 'chat_cron_occurrences scheduling snapshot is immutable'
                        USING ERRCODE = 'restrict_violation';
                END IF;

                IF NEW.prompt IS DISTINCT FROM OLD.prompt
                    AND NOT (
                        NEW.prompt IS NULL
                        AND OLD.prompt IS NOT NULL
                        AND NEW.status IN ('delivered', 'failed', 'cancelled')
                    )
                THEN
                    RAISE EXCEPTION 'chat_cron_occurrences prompt can only be purged on a terminal occurrence'
                        USING ERRCODE = 'restrict_violation';
                END IF;

                IF OLD.execution_api_key_id IS NOT NULL AND NEW.execution_api_key_id IS DISTINCT FROM OLD.execution_api_key_id THEN
                    RAISE EXCEPTION 'chat_cron_occurrences execution_api_key_id is set once at admission'
                        USING ERRCODE = 'restrict_violation';
                END IF;

                IF OLD.destination_chat_id IS NOT NULL AND NEW.destination_chat_id IS DISTINCT FROM OLD.destination_chat_id THEN
                    RAISE EXCEPTION 'chat_cron_occurrences destination_chat_id is stable'
                        USING ERRCODE = 'restrict_violation';
                END IF;

                IF OLD.turn_id IS NOT NULL AND NEW.turn_id IS DISTINCT FROM OLD.turn_id THEN
                    RAISE EXCEPTION 'chat_cron_occurrences turn_id is stable'
                        USING ERRCODE = 'restrict_violation';
                END IF;

                IF OLD.dispatch_mode IS NOT NULL AND NEW.dispatch_mode IS DISTINCT FROM OLD.dispatch_mode THEN
                    RAISE EXCEPTION 'chat_cron_occurrences dispatch_mode is stable'
                        USING ERRCODE = 'restrict_violation';
                END IF;

                RETURN NEW;
            END;
            $$ LANGUAGE plpgsql;

            CREATE TRIGGER chat_cron_occurrences_immutable_snapshot
                BEFORE UPDATE ON chat_cron_occurrences
                FOR EACH ROW
                EXECUTE FUNCTION chat_cron_occurrences_immutable_snapshot();
            SQL);
    }

    public function down(): void
    {
        Schema::dropIfExists('chat_cron_guards');
        Schema::dropIfExists('chat_cron_occurrences');
        Schema::dropIfExists('chat_crons');

        DB::unprepared('DROP FUNCTION IF EXISTS chat_cron_occurrences_immutable_snapshot()');
        DB::unprepared('DROP FUNCTION IF EXISTS chat_crons_immutable_envelope()');
    }

    private function refuseUnexpectedLegacyChatCronTables(): void
    {
        foreach (['chat_crons', 'chat_cron_occurrences', 'chat_cron_guards'] as $table) {
            if (Schema::hasTable($table)) {
                throw new RuntimeException(
                    "Refusing to create the project chat crons schema: the table {$table} already exists and may hold unexpected pre-tenancy chat cron rows.",
                );
            }
        }
    }
};
