<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('chat_events', function (Blueprint $table) {
            $table->string('id', 31)->primary();
            $table->string('chat_id', 30);
            $table->string('workspace_id', 30);
            $table->bigInteger('seq');
            $table->text('turn_id')->nullable();
            $table->text('type');
            $table->timestampTz('ts');
            $table->jsonb('agent')->nullable();
            $table->jsonb('data')->default('{}');

            $table->unique(['chat_id', 'seq']);
            $table->index('chat_id');
            $table->index('workspace_id');
            $table->index('ts');

            $table->foreign('chat_id')
                ->references('id')
                ->on('chats')
                ->cascadeOnDelete();
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('chat_events');
    }
};
