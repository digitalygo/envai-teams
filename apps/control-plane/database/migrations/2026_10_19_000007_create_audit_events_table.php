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
        Schema::create('audit_events', function (Blueprint $table): void {
            $table->string('id', 30)->primary();
            $table->string('actor_type', 20);
            $table->string('actor_id', 30)->nullable();
            $table->string('company_id', 30)->nullable();
            $table->string('project_id', 30)->nullable();
            $table->string('action', 80);
            $table->string('target_type', 40)->nullable();
            $table->string('target_id', 30)->nullable();
            $table->string('result', 10);
            $table->string('request_id', 64);
            $table->jsonb('metadata')->nullable();
            $table->timestamps();

            $table->index(['actor_type', 'actor_id']);
            $table->index(['company_id', 'created_at']);
            $table->index(['project_id', 'created_at']);
            $table->index(['action', 'created_at']);
            $table->index('request_id');
        });

        DB::statement("ALTER TABLE audit_events ADD CONSTRAINT audit_events_actor_type_check CHECK (actor_type IN ('user', 'api_key', 'system', 'anonymous'))");
        DB::statement("ALTER TABLE audit_events ADD CONSTRAINT audit_events_result_check CHECK (result IN ('success', 'failure'))");
        DB::statement("ALTER TABLE audit_events ADD CONSTRAINT audit_events_actor_identity_check CHECK ((actor_type IN ('user', 'api_key') AND actor_id IS NOT NULL) OR (actor_type IN ('system', 'anonymous') AND actor_id IS NULL))");
        DB::statement("ALTER TABLE audit_events ADD CONSTRAINT audit_events_metadata_object_check CHECK (metadata IS NULL OR jsonb_typeof(metadata) = 'object')");
    }

    public function down(): void
    {
        Schema::dropIfExists('audit_events');
    }
};
