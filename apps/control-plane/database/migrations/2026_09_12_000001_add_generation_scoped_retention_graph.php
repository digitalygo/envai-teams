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
        $this->guardForeignKeys();

        Schema::table('image_uploads', function (Blueprint $table): void {
            $table->string('request_id', 30)->nullable();
            $table->timestampTz('bound_at')->nullable();
            $table->string('status')->default('ready');
            $table->json('encryption_envelope')->nullable();

            $table->index('request_id');
            $table->index('status');
            $table->foreign('request_id')
                ->references('id')
                ->on('image_generation_requests')
                ->cascadeOnDelete();
        });

        Schema::table('image_generation_provider_events', function (Blueprint $table): void {
            $table->dropIndex(['provider_event_id']);
            $table->text('provider_event_id')->nullable()->change();
            $table->text('provider_job_id')->nullable()->change();
            $table->string('provider_event_id_lookup', 64)->nullable()->index();
            $table->string('provider_job_id_lookup', 64)->nullable()->index();
            $table->string('request_id', 30)->nullable(false)->change();
            $table->string('attempt_id', 30)->nullable(false)->change();
            $table->foreign('request_id')
                ->references('id')
                ->on('image_generation_requests')
                ->cascadeOnDelete();
            $table->foreign('attempt_id')
                ->references('id')
                ->on('image_generation_attempts')
                ->cascadeOnDelete();

            DB::statement(<<<'SQL'
                CREATE UNIQUE INDEX image_generation_provider_events_webhook_dedup_unique
                    ON image_generation_provider_events (provider, attempt_id, payload_hash)
                    WHERE event_kind = 'webhook'
                SQL);
        });

        Schema::table('image_generation_delivery_events', function (Blueprint $table): void {
            $table->string('request_id', 30)->change();
            $table->text('target_url')->default('')->change();
            $table->foreign('request_id')
                ->references('id')
                ->on('image_generation_requests')
                ->cascadeOnDelete();
        });

        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->dropIndex(['callback_token']);
            $table->dropIndex(['provider_job_id']);
            $table->dropIndex(['provider_request_id']);

            $table->text('webhook_url')->default('')->change();
            $table->text('callback_token')->default('')->change();
            $table->text('provider_request_id')->nullable()->change();
            $table->text('provider_job_id')->nullable()->change();
            $table->string('error_code')->nullable()->index();
            $table->string('provider_request_id_lookup', 64)->nullable()->index();
            $table->string('provider_job_id_lookup', 64)->nullable()->index();
            $table->string('callback_token_lookup', 64)->nullable()->index();
        });

        DB::statement('ALTER TABLE image_generation_requests ALTER COLUMN created_at SET NOT NULL');
        DB::statement('ALTER TABLE image_generation_requests ALTER COLUMN expires_at SET NOT NULL');
        DB::statement('ALTER TABLE image_generation_requests ALTER COLUMN expires_at DROP DEFAULT');
        DB::statement("ALTER TABLE image_generation_requests ADD CONSTRAINT image_generation_requests_expires_at_check CHECK (created_at IS NOT NULL AND expires_at IS NOT NULL AND expires_at = created_at + interval '2 hours')");
        DB::unprepared(<<<'SQL'
            CREATE OR REPLACE FUNCTION image_generation_requests_deadline_immutable() RETURNS trigger AS $$
            BEGIN
                IF NEW.created_at IS DISTINCT FROM OLD.created_at OR NEW.expires_at IS DISTINCT FROM OLD.expires_at THEN
                    RAISE EXCEPTION 'image_generation_requests created_at and expires_at are immutable'
                        USING ERRCODE = 'restrict_violation';
                END IF;

                RETURN NEW;
            END;
            $$ LANGUAGE plpgsql;

            DROP TRIGGER IF EXISTS image_generation_requests_deadline_immutable ON image_generation_requests;

            CREATE TRIGGER image_generation_requests_deadline_immutable
                BEFORE UPDATE ON image_generation_requests
                FOR EACH ROW
                EXECUTE FUNCTION image_generation_requests_deadline_immutable();
            SQL);

        Schema::table('image_generation_attempts', function (Blueprint $table): void {
            $table->dropIndex(['callback_token']);
            $table->dropIndex(['provider_job_id']);
            $table->dropIndex(['provider_request_id']);

            $table->text('callback_token')->default('')->change();
            $table->text('provider_request_id')->nullable()->change();
            $table->text('provider_job_id')->nullable()->change();
            $table->string('error_code')->nullable()->index();
            $table->string('provider_request_id_lookup', 64)->nullable()->index();
            $table->string('provider_job_id_lookup', 64)->nullable()->index();
            $table->string('callback_token_lookup', 64)->nullable()->index();
        });

        Schema::create('media_storage_objects', function (Blueprint $table): void {
            $table->string('id', 30)->primary();
            $table->string('object_kind');
            $table->string('scope_id', 30)->index();
            $table->string('request_id', 30)->nullable()->index();
            $table->string('disk');
            $table->string('object_key');
            $table->string('delete_state');
            $table->string('write_token', 64)->nullable();
            $table->timestampTz('write_expires_at')->nullable();
            $table->string('reclaim_token', 64)->nullable();
            $table->timestampTz('reclaim_expires_at')->nullable();
            $table->timestampTz('written_at')->nullable();
            $table->unsignedInteger('delete_attempts')->default(0);
            $table->timestampTz('last_attempt_at')->nullable();
            $table->timestampTz('next_attempt_at')->nullable();
            $table->string('last_error_code')->nullable();
            $table->timestamps();

            $table->unique(['disk', 'object_key']);
            $table->index(['delete_state', 'next_attempt_at']);
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('media_storage_objects');

        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->dropIndex(['error_code']);
            $table->dropIndex(['provider_request_id_lookup']);
            $table->dropIndex(['provider_job_id_lookup']);
            $table->dropIndex(['callback_token_lookup']);
            $table->dropColumn([
                'error_code',
                'provider_request_id_lookup',
                'provider_job_id_lookup',
                'callback_token_lookup',
            ]);
            $table->string('webhook_url')->default('')->change();
            $table->string('callback_token')->default('')->change();
            $table->string('provider_request_id')->nullable()->change();
            $table->string('provider_job_id')->nullable()->change();
            $table->index('callback_token');
            $table->index('provider_job_id');
            $table->index('provider_request_id');
        });

        DB::unprepared('DROP TRIGGER IF EXISTS image_generation_requests_deadline_immutable ON image_generation_requests');
        DB::unprepared('DROP FUNCTION IF EXISTS image_generation_requests_deadline_immutable()');
        DB::statement('ALTER TABLE image_generation_requests DROP CONSTRAINT IF EXISTS image_generation_requests_expires_at_check');
        DB::statement('ALTER TABLE image_generation_requests ALTER COLUMN expires_at DROP DEFAULT');
        DB::statement('ALTER TABLE image_generation_requests ALTER COLUMN expires_at DROP NOT NULL');
        DB::statement('ALTER TABLE image_generation_requests ALTER COLUMN created_at DROP NOT NULL');

        Schema::table('image_generation_attempts', function (Blueprint $table): void {
            $table->dropIndex(['error_code']);
            $table->dropIndex(['provider_request_id_lookup']);
            $table->dropIndex(['provider_job_id_lookup']);
            $table->dropIndex(['callback_token_lookup']);
            $table->dropColumn([
                'error_code',
                'provider_request_id_lookup',
                'provider_job_id_lookup',
                'callback_token_lookup',
            ]);
            $table->string('callback_token')->default('')->change();
            $table->string('provider_request_id')->nullable()->change();
            $table->string('provider_job_id')->nullable()->change();
            $table->index('callback_token');
            $table->index('provider_job_id');
            $table->index('provider_request_id');
        });

        Schema::table('image_generation_delivery_events', function (Blueprint $table): void {
            $table->dropForeign(['request_id']);
        });

        Schema::table('image_generation_delivery_events', function (Blueprint $table): void {
            $table->string('request_id', 30)->default('')->change();
            $table->string('target_url')->default('')->change();
        });

        Schema::table('image_generation_provider_events', function (Blueprint $table): void {
            DB::statement('DROP INDEX IF EXISTS image_generation_provider_events_webhook_dedup_unique');
            $table->dropIndex(['provider_event_id_lookup']);
            $table->dropIndex(['provider_job_id_lookup']);
            $table->dropColumn(['provider_event_id_lookup', 'provider_job_id_lookup']);
            $table->string('provider_event_id')->nullable()->change();
            $table->string('provider_job_id')->nullable()->change();
            $table->index('provider_event_id');
            $table->dropForeign(['request_id']);
            $table->dropForeign(['attempt_id']);
        });

        Schema::table('image_generation_provider_events', function (Blueprint $table): void {
            $table->string('request_id', 30)->nullable()->default(null)->change();
            $table->string('attempt_id', 30)->nullable()->default(null)->change();
        });

        Schema::table('image_uploads', function (Blueprint $table): void {
            $table->dropForeign(['request_id']);
            $table->dropIndex(['request_id']);
            $table->dropIndex(['status']);
            $table->dropColumn(['request_id', 'bound_at', 'status', 'encryption_envelope']);
        });
    }

    private function guardForeignKeys(): void
    {
        $this->guardDeadlines();
        $this->guardOrphans('image_generation_provider_events', 'request_id', 'image_generation_requests');
        $this->guardOrphans('image_generation_provider_events', 'attempt_id', 'image_generation_attempts');
        $this->guardOrphans('image_generation_delivery_events', 'request_id', 'image_generation_requests');
    }

    private function guardDeadlines(): void
    {
        $invalidDeadline = DB::table('image_generation_requests')
            ->where(function ($query): void {
                $query->whereNull('created_at')
                    ->orWhereNull('expires_at')
                    ->orWhereRaw("expires_at <> created_at + interval '2 hours'");
            })
            ->count();

        if ($invalidDeadline > 0) {
            throw new RuntimeException(sprintf(
                'Cannot enforce the generation deadline: %d image_generation_requests row(s) do not satisfy expires_at = created_at + interval \'2 hours\'. Resolve them before running this migration.',
                $invalidDeadline,
            ));
        }

        $incompleteProviderEvent = DB::table('image_generation_provider_events')
            ->where(function ($query): void {
                $query->whereNull('request_id')->orWhere('request_id', '');
            })
            ->orWhere(function ($query): void {
                $query->whereNull('attempt_id')->orWhere('attempt_id', '');
            })
            ->count();

        if ($incompleteProviderEvent > 0) {
            throw new RuntimeException(sprintf(
                'Cannot enforce generation-scoped provider events: %d row(s) in image_generation_provider_events lack a request or attempt. Resolve them before running this migration.',
                $incompleteProviderEvent,
            ));
        }
    }

    private function guardOrphans(string $table, string $column, string $parentTable): void
    {
        $orphans = DB::table($table)
            ->whereNotNull($column)
            ->whereNotExists(function ($query) use ($column, $parentTable, $table): void {
                $query->selectRaw('1')
                    ->from($parentTable)
                    ->whereColumn($parentTable.'.id', $table.'.'.$column);
            })
            ->count();

        if ($orphans > 0) {
            throw new RuntimeException(sprintf(
                'Cannot add generation-scoped foreign keys: %d row(s) in %s have a %s that does not exist in %s. Resolve the orphan records before running this migration.',
                $orphans,
                $table,
                $column,
                $parentTable,
            ));
        }
    }
};
