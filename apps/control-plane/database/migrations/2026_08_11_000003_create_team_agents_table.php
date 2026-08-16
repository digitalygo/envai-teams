<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('team_agents', function (Blueprint $table) {
            $table->string('team_id', 31);
            $table->string('user_id', 30);
            $table->string('agent_definition_id', 30);
            $table->integer('position');
            $table->string('role')->nullable();
            $table->timestamps();

            $table->primary(['team_id', 'agent_definition_id']);
            $table->unique(['team_id', 'position']);
            $table->foreign(['team_id', 'user_id'])
                ->references(['id', 'user_id'])
                ->on('teams')
                ->cascadeOnDelete();
            $table->foreign(['agent_definition_id', 'user_id'])
                ->references(['id', 'user_id'])
                ->on('agent_definitions')
                ->cascadeOnDelete();
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('team_agents');
    }
};
