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
        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->dropForeign(['user_id']);
            $table->dropIndex(['user_id']);
        });

        Schema::table('image_uploads', function (Blueprint $table): void {
            $table->dropForeign(['user_id']);
            $table->dropIndex(['user_id']);
        });

        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->renameColumn('user_id', 'created_by_user_id');
        });

        Schema::table('image_uploads', function (Blueprint $table): void {
            $table->renameColumn('user_id', 'created_by_user_id');
        });

        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->string('created_by_user_id', 30)->nullable()->change();
            $table->string('project_id', 30)->nullable();
            $table->string('api_key_id', 30)->nullable();
            $table->decimal('billing_contribution_amount', 30, 12)->nullable();
            $table->string('billing_contribution_currency', 3)->nullable();
            $table->string('billing_contribution_category', 40)->nullable();
            $table->string('billing_contribution_provenance', 20)->nullable();
            $table->index(['project_id', 'created_at', 'id']);
            $table->index(['project_id', 'api_key_id']);
            $table->index('created_by_user_id');
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
            $table->foreign('created_by_user_id')->references('id')->on('users')->nullOnDelete();
        });

        Schema::table('image_uploads', function (Blueprint $table): void {
            $table->string('created_by_user_id', 30)->nullable()->change();
            $table->string('project_id', 30)->nullable();
            $table->string('api_key_id', 30)->nullable();
            $table->index(['project_id', 'created_at', 'id']);
            $table->index(['project_id', 'api_key_id']);
            $table->index('created_by_user_id');
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
            $table->foreign('created_by_user_id')->references('id')->on('users')->nullOnDelete();
        });

        Schema::table('chat_attachments', function (Blueprint $table): void {
            $table->dropForeign(['user_id']);
        });

        Schema::table('chat_attachments', function (Blueprint $table): void {
            $table->renameColumn('user_id', 'created_by_user_id');
        });

        Schema::table('chat_attachments', function (Blueprint $table): void {
            $table->string('created_by_user_id', 40)->nullable()->change();
            $table->string('project_id', 30)->nullable();
            $table->string('api_key_id', 30)->nullable();
            $table->index(['project_id', 'chat_id']);
            $table->index(['project_id', 'api_key_id']);
            $table->index('created_by_user_id');
            $table->foreign(['workspace_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('workspaces')
                ->restrictOnDelete();
            $table->foreign(['chat_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('chats')
                ->restrictOnDelete();
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
            $table->foreign('created_by_user_id')->references('id')->on('users')->nullOnDelete();
        });

        Schema::create('content_cleanup_intents', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('kind', 20);
            $table->string('company_id', 30)->nullable();
            $table->string('project_id', 30)->nullable();
            $table->string('workspace_id', 30)->nullable();
            $table->string('chat_id', 30)->nullable();
            $table->string('status', 20)->default('pending');
            $table->unsignedInteger('attempts')->default(0);
            $table->timestampTz('deadline_at');
            $table->timestampTz('started_at')->nullable();
            $table->timestampTz('finished_at')->nullable();
            $table->string('last_error_code', 120)->nullable();
            $table->timestampsTz();

            $table->index(['status', 'deadline_at']);
            $table->index('company_id');
            $table->index('project_id');
            $table->index('workspace_id');
            $table->index('chat_id');
        });

        Schema::create('media_billing_aggregates', function (Blueprint $table): void {
            $table->string('id', 40)->primary();
            $table->string('project_id', 30);
            $table->string('api_key_id', 30);
            $table->date('admission_day');
            $table->string('currency', 3);
            $table->string('cost_category', 40);
            $table->decimal('priced_total', 30, 12)->default(0);
            $table->unsignedBigInteger('priced_observations')->default(0);
            $table->unsignedBigInteger('unknown_observations')->default(0);
            $table->timestampsTz();

            $table->unique(
                ['project_id', 'api_key_id', 'admission_day', 'currency', 'cost_category'],
                'media_billing_aggregates_scope_unique',
            );
            $table->index(['project_id', 'admission_day']);
            $table->foreign(['api_key_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('api_keys')
                ->restrictOnDelete();
        });

        if (DB::getDriverName() === 'pgsql') {
            DB::statement("ALTER TABLE content_cleanup_intents ADD CONSTRAINT content_cleanup_intents_domain_check CHECK (kind IN ('company','project','workspace','chat') AND status IN ('pending','processing','completed','failed') AND attempts >= 0)");
            DB::statement('ALTER TABLE media_billing_aggregates ADD CONSTRAINT media_billing_aggregates_totals_check CHECK (priced_total >= 0 AND priced_observations >= 0 AND unknown_observations >= 0)');
            DB::statement("ALTER TABLE image_generation_requests ADD CONSTRAINT image_generation_requests_billing_contribution_check CHECK (billing_contribution_provenance IS NULL OR (billing_contribution_provenance IN ('priced','unknown') AND billing_contribution_category IS NOT NULL AND billing_contribution_currency IS NOT NULL AND ((billing_contribution_provenance = 'priced' AND billing_contribution_amount IS NOT NULL AND billing_contribution_amount >= 0) OR (billing_contribution_provenance = 'unknown' AND billing_contribution_amount IS NULL))))");
        }
    }

    public function down(): void
    {
        if (DB::getDriverName() === 'pgsql') {
            DB::statement('ALTER TABLE image_generation_requests DROP CONSTRAINT IF EXISTS image_generation_requests_billing_contribution_check');
        }

        Schema::dropIfExists('media_billing_aggregates');
        Schema::dropIfExists('content_cleanup_intents');

        Schema::table('chat_attachments', function (Blueprint $table): void {
            $table->dropForeign(['workspace_id', 'project_id']);
            $table->dropForeign(['chat_id', 'project_id']);
            $table->dropForeign(['api_key_id', 'project_id']);
            $table->dropForeign(['created_by_user_id']);
            $table->dropIndex(['project_id', 'chat_id']);
            $table->dropIndex(['project_id', 'api_key_id']);
            $table->dropIndex(['created_by_user_id']);
            $table->dropColumn(['project_id', 'api_key_id']);
        });

        Schema::table('chat_attachments', function (Blueprint $table): void {
            $table->renameColumn('created_by_user_id', 'user_id');
        });

        Schema::table('chat_attachments', function (Blueprint $table): void {
            $table->string('user_id', 40)->nullable(false)->change();
            $table->foreign('user_id')->references('id')->on('users')->restrictOnDelete();
        });

        Schema::table('image_uploads', function (Blueprint $table): void {
            $table->dropForeign(['api_key_id', 'project_id']);
            $table->dropForeign(['created_by_user_id']);
            $table->dropIndex(['project_id', 'created_at', 'id']);
            $table->dropIndex(['project_id', 'api_key_id']);
            $table->dropIndex(['created_by_user_id']);
            $table->dropColumn(['project_id', 'api_key_id']);
        });

        Schema::table('image_uploads', function (Blueprint $table): void {
            $table->renameColumn('created_by_user_id', 'user_id');
        });

        Schema::table('image_uploads', function (Blueprint $table): void {
            $table->string('user_id', 30)->nullable()->change();
            $table->index('user_id');
            $table->foreign('user_id')->references('id')->on('users')->nullOnDelete();
        });

        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->dropForeign(['api_key_id', 'project_id']);
            $table->dropForeign(['created_by_user_id']);
            $table->dropIndex(['project_id', 'created_at', 'id']);
            $table->dropIndex(['project_id', 'api_key_id']);
            $table->dropIndex(['created_by_user_id']);
            $table->dropColumn([
                'project_id',
                'api_key_id',
                'billing_contribution_amount',
                'billing_contribution_currency',
                'billing_contribution_category',
                'billing_contribution_provenance',
            ]);
        });

        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->renameColumn('created_by_user_id', 'user_id');
        });

        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->string('user_id', 30)->nullable()->change();
            $table->index('user_id');
            $table->foreign('user_id')->references('id')->on('users')->nullOnDelete();
        });
    }
};
