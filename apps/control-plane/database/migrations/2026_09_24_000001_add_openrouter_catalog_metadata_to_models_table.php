<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('models', function (Blueprint $table): void {
            $table->string('canonical_slug')->nullable();
            $table->text('description')->nullable();
            $table->bigInteger('context_length')->nullable();
            $table->bigInteger('max_completion_tokens')->nullable();
            $table->jsonb('pricing')->nullable();
            $table->jsonb('architecture')->nullable();
            $table->jsonb('supported_parameters')->nullable();
            $table->jsonb('default_parameters')->nullable();
            $table->jsonb('reasoning')->nullable();
            $table->date('knowledge_cutoff')->nullable();
            $table->date('upstream_expiration_date')->nullable();
            $table->jsonb('alias_target')->nullable();
            $table->string('hugging_face_id')->nullable();
            $table->boolean('is_moderated')->nullable();
            $table->boolean('upstream_available')->default(true);
            $table->timestampTz('last_seen_at', 6)->nullable();
            $table->timestampTz('synced_at', 6)->nullable();
            $table->string('upstream_payload_hash', 64)->nullable();
        });
    }

    public function down(): void
    {
        Schema::table('models', function (Blueprint $table): void {
            $table->dropColumn([
                'canonical_slug',
                'description',
                'context_length',
                'max_completion_tokens',
                'pricing',
                'architecture',
                'supported_parameters',
                'default_parameters',
                'reasoning',
                'knowledge_cutoff',
                'upstream_expiration_date',
                'alias_target',
                'hugging_face_id',
                'is_moderated',
                'upstream_available',
                'last_seen_at',
                'synced_at',
                'upstream_payload_hash',
            ]);
        });
    }
};
