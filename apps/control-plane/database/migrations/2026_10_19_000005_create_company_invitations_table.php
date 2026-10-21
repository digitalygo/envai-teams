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
        Schema::create('company_invitations', function (Blueprint $table): void {
            $table->string('id', 30)->primary();
            $table->string('company_id', 30);
            $table->string('email');
            $table->string('role', 5);
            $table->string('token_hash', 64)->unique();
            $table->timestampTz('expires_at');
            $table->string('status', 10)->default('pending');
            $table->string('accepted_user_id', 30)->nullable();
            $table->timestampTz('accepted_at')->nullable();
            $table->string('invited_by_user_id', 30)->nullable();
            $table->timestamps();

            $table->index(['company_id', 'status']);
            $table->foreign('company_id')
                ->references('id')
                ->on('companies')
                ->cascadeOnDelete();
            $table->foreign('accepted_user_id')
                ->references('id')
                ->on('users')
                ->nullOnDelete();
            $table->foreign('invited_by_user_id')
                ->references('id')
                ->on('users')
                ->nullOnDelete();
        });

        DB::statement('ALTER TABLE company_invitations ADD CONSTRAINT company_invitations_email_normalized_check CHECK (email = lower(btrim(email)))');
        DB::statement("ALTER TABLE company_invitations ADD CONSTRAINT company_invitations_domain_check CHECK (role IN ('user', 'admin') AND status IN ('pending', 'accepted', 'revoked', 'expired'))");
        DB::statement("CREATE UNIQUE INDEX company_invitations_pending_company_email_unique ON company_invitations (company_id, lower(btrim(email))) WHERE status = 'pending'");
    }

    public function down(): void
    {
        Schema::dropIfExists('company_invitations');
    }
};
