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
        Schema::create('pii_dictionary_scopes', function (Blueprint $table): void {
            $table->string('chat_id', 40)->primary();
            $table->string('user_id', 40);
            $table->string('workspace_id', 40);
            $table->unsignedBigInteger('revision')->default(0);
            $table->text('envelope');
            $table->timestampTz('expires_at');
            $table->timestampTz('created_at');
            $table->timestampTz('updated_at');
            $table->index('expires_at');
            $table->foreign('chat_id')->references('id')->on('chats')->cascadeOnDelete();
            $table->foreign('user_id')->references('id')->on('users')->cascadeOnDelete();
            $table->foreign('workspace_id')->references('id')->on('workspaces')->cascadeOnDelete();
        });
        Schema::create('pii_dictionary_turns', function (Blueprint $table): void {
            $table->string('turn_id', 80)->primary();
            $table->string('chat_id', 40);
            $table->string('user_id', 40);
            $table->string('workspace_id', 40);
            $table->string('claim_token', 80);
            $table->unsignedBigInteger('claim_fence');
            $table->unsignedBigInteger('revision')->default(0);
            $table->text('envelope');
            $table->timestampTz('expires_at');
            $table->timestampTz('created_at');
            $table->timestampTz('updated_at');
            $table->index('expires_at');
            $table->foreign('turn_id')->references('turn_id')->on('execution_turn_journal')->cascadeOnDelete();
            $table->foreign('chat_id')->references('id')->on('chats')->cascadeOnDelete();
            $table->foreign('user_id')->references('id')->on('users')->cascadeOnDelete();
            $table->foreign('workspace_id')->references('id')->on('workspaces')->cascadeOnDelete();
        });
        if (DB::getDriverName() === 'pgsql') {
            DB::statement('ALTER TABLE pii_dictionary_scopes ADD CONSTRAINT pii_dictionary_scopes_revision_nonnegative CHECK (revision >= 0)');
            DB::statement('ALTER TABLE pii_dictionary_turns ADD CONSTRAINT pii_dictionary_turns_revision_nonnegative CHECK (revision >= 0)');
            DB::statement('ALTER TABLE pii_dictionary_turns ADD CONSTRAINT pii_dictionary_turns_claim_fence_nonnegative CHECK (claim_fence >= 0)');
        }
    }

    public function down(): void
    {
        Schema::dropIfExists('pii_dictionary_turns');
        Schema::dropIfExists('pii_dictionary_scopes');
    }
};
