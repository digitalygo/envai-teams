<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('chat_contexts', function (Blueprint $table) {
            $table->string('chat_id', 30)->primary();
            $table->string('workspace_id', 30);
            $table->jsonb('context');
            $table->bigInteger('compact_at_seq')->nullable();
            $table->timestampTz('updated_at')->useCurrent();

            $table->foreign('chat_id')
                ->references('id')
                ->on('chats')
                ->cascadeOnDelete();

            $table->index('updated_at');
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('chat_contexts');
    }
};
