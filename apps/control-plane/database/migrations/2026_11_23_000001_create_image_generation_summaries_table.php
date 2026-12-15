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
        Schema::create('image_generation_summaries', function (Blueprint $table): void {
            $table->string('id', 30)->primary();
            $table->string('project_id', 30);
            $table->string('model', 255);
            $table->string('provider', 255)->nullable();
            $table->string('status', 32);
            $table->timestamp('created_at', 0);
            $table->timestamp('submitted_at', 0)->nullable();
            $table->timestamp('completed_at', 0)->nullable();
            $table->timestamp('expires_at', 0);
            $table->integer('queue_ms')->nullable();
            $table->integer('run_ms')->nullable();
            $table->integer('total_ms')->nullable();
            $table->timestamp('updated_at', 0)->nullable();
        });

        if (DB::getDriverName() === 'pgsql') {
            DB::statement('CREATE INDEX image_generation_summaries_project_created_id_index ON image_generation_summaries (project_id, created_at DESC, id DESC)');

            DB::unprepared(<<<'SQL'
                CREATE OR REPLACE FUNCTION image_generation_summaries_insert_sync() RETURNS trigger AS $$
                DECLARE
                    v_provider varchar(255);
                    v_queue_ms integer;
                    v_run_ms integer;
                    v_total_ms integer;
                BEGIN
                    IF NEW.project_id IS NULL OR NEW.project_id = '' OR NEW.expires_at IS NULL OR NEW.created_at IS NULL THEN
                        RETURN NEW;
                    END IF;

                    IF NOT EXISTS (
                        SELECT 1
                        FROM projects p
                        INNER JOIN companies c ON c.id = p.company_id
                        WHERE p.id = NEW.project_id
                          AND p.deleted_at IS NULL
                          AND c.deleted_at IS NULL
                    ) THEN
                        RETURN NEW;
                    END IF;

                    v_provider := NULLIF(NEW.provider, '');

                    v_queue_ms := CASE
                        WHEN NEW.submitted_at IS NOT NULL AND NEW.created_at IS NOT NULL AND NEW.submitted_at >= NEW.created_at
                            THEN ROUND(EXTRACT(EPOCH FROM (NEW.submitted_at - NEW.created_at)) * 1000)::integer
                        ELSE NULL
                    END;

                    v_run_ms := CASE
                        WHEN NEW.completed_at IS NOT NULL AND NEW.submitted_at IS NOT NULL AND NEW.completed_at >= NEW.submitted_at
                            THEN ROUND(EXTRACT(EPOCH FROM (NEW.completed_at - NEW.submitted_at)) * 1000)::integer
                        ELSE NULL
                    END;

                    v_total_ms := CASE
                        WHEN NEW.completed_at IS NOT NULL AND NEW.created_at IS NOT NULL AND NEW.completed_at >= NEW.created_at
                            THEN ROUND(EXTRACT(EPOCH FROM (NEW.completed_at - NEW.created_at)) * 1000)::integer
                        ELSE NULL
                    END;

                    INSERT INTO image_generation_summaries (
                        id,
                        project_id,
                        model,
                        provider,
                        status,
                        created_at,
                        submitted_at,
                        completed_at,
                        expires_at,
                        queue_ms,
                        run_ms,
                        total_ms,
                        updated_at
                    ) VALUES (
                        NEW.id,
                        NEW.project_id,
                        NEW.model,
                        v_provider,
                        NEW.status,
                        NEW.created_at,
                        NEW.submitted_at,
                        NEW.completed_at,
                        NEW.expires_at,
                        v_queue_ms,
                        v_run_ms,
                        v_total_ms,
                        COALESCE(NEW.updated_at, NEW.created_at)
                    )
                    ON CONFLICT (id) DO NOTHING;

                    RETURN NEW;
                END;
                $$ LANGUAGE plpgsql;

                DROP TRIGGER IF EXISTS image_generation_summaries_sync_insert ON image_generation_requests;

                CREATE TRIGGER image_generation_summaries_sync_insert
                    AFTER INSERT ON image_generation_requests
                    FOR EACH ROW
                    EXECUTE FUNCTION image_generation_summaries_insert_sync();

                CREATE OR REPLACE FUNCTION image_generation_summaries_update_sync() RETURNS trigger AS $$
                BEGIN
                    UPDATE image_generation_summaries AS s
                    SET
                        provider = COALESCE(NULLIF(NEW.provider, ''), s.provider),
                        status = NEW.status,
                        submitted_at = COALESCE(s.submitted_at, NEW.submitted_at),
                        completed_at = COALESCE(s.completed_at, NEW.completed_at),
                        queue_ms = CASE
                            WHEN COALESCE(s.submitted_at, NEW.submitted_at) IS NOT NULL
                                AND s.created_at IS NOT NULL
                                AND COALESCE(s.submitted_at, NEW.submitted_at) >= s.created_at
                                THEN ROUND(EXTRACT(EPOCH FROM (COALESCE(s.submitted_at, NEW.submitted_at) - s.created_at)) * 1000)::integer
                            ELSE NULL
                        END,
                        run_ms = CASE
                            WHEN COALESCE(s.completed_at, NEW.completed_at) IS NOT NULL
                                AND COALESCE(s.submitted_at, NEW.submitted_at) IS NOT NULL
                                AND COALESCE(s.completed_at, NEW.completed_at) >= COALESCE(s.submitted_at, NEW.submitted_at)
                                THEN ROUND(EXTRACT(EPOCH FROM (COALESCE(s.completed_at, NEW.completed_at) - COALESCE(s.submitted_at, NEW.submitted_at))) * 1000)::integer
                            ELSE NULL
                        END,
                        total_ms = CASE
                            WHEN COALESCE(s.completed_at, NEW.completed_at) IS NOT NULL
                                AND s.created_at IS NOT NULL
                                AND COALESCE(s.completed_at, NEW.completed_at) >= s.created_at
                                THEN ROUND(EXTRACT(EPOCH FROM (COALESCE(s.completed_at, NEW.completed_at) - s.created_at)) * 1000)::integer
                            ELSE NULL
                        END,
                        updated_at = COALESCE(NEW.updated_at, CURRENT_TIMESTAMP)
                    WHERE s.id = NEW.id
                      AND NEW.expires_at > clock_timestamp()
                      AND EXISTS (
                          SELECT 1
                          FROM projects p
                          INNER JOIN companies c ON c.id = p.company_id
                          WHERE p.id = s.project_id
                            AND p.deleted_at IS NULL
                            AND c.deleted_at IS NULL
                      );

                    RETURN NEW;
                END;
                $$ LANGUAGE plpgsql;

                DROP TRIGGER IF EXISTS image_generation_summaries_sync_update ON image_generation_requests;

                CREATE TRIGGER image_generation_summaries_sync_update
                    AFTER UPDATE OF status, provider, submitted_at, completed_at ON image_generation_requests
                    FOR EACH ROW
                    EXECUTE FUNCTION image_generation_summaries_update_sync();
                SQL);
        } else {
            Schema::table('image_generation_summaries', function (Blueprint $table): void {
                $table->index(['project_id', 'created_at', 'id'], 'image_generation_summaries_project_created_id_index');
            });
        }
    }

    public function down(): void
    {
        if (DB::getDriverName() === 'pgsql') {
            DB::unprepared(<<<'SQL'
                DROP TRIGGER IF EXISTS image_generation_summaries_sync_insert ON image_generation_requests;
                DROP FUNCTION IF EXISTS image_generation_summaries_insert_sync();
                DROP TRIGGER IF EXISTS image_generation_summaries_sync_update ON image_generation_requests;
                DROP FUNCTION IF EXISTS image_generation_summaries_update_sync();
                SQL);
        }

        Schema::dropIfExists('image_generation_summaries');
    }
};
