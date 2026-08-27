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
        $mismatched = DB::table('workspace_tools as t')
            ->leftJoin('workspaces as w', 'w.id', '=', 't.workspace_id')
            ->where(fn ($query) => $query->whereNull('w.id')->orWhereColumn('t.user_id', '!=', 'w.user_id'))
            ->count();

        if ($mismatched > 0) {
            throw new RuntimeException('Refusing to migrate workspace_tools to user_tools: a tool row is not owned by the owner of its workspace.');
        }

        $seen = [];

        foreach (DB::table('workspace_tools')->orderByDesc('updated_at')->orderByDesc('created_at')->orderByDesc('id')->get(['id', 'user_id', 'name']) as $tool) {
            $key = $tool->user_id.'|'.$tool->name;

            if (isset($seen[$key])) {
                DB::table('workspace_tools')->where('id', $tool->id)->delete();
            } else {
                $seen[$key] = true;
            }
        }

        Schema::table('workspace_tools', function (Blueprint $table) {
            $table->dropForeign(['workspace_id']);
            $table->dropUnique(['workspace_id', 'name']);
            $table->dropIndex(['user_id']);
        });

        Schema::rename('workspace_tools', 'user_tools');

        Schema::table('user_tools', function (Blueprint $table) {
            $table->dropColumn('workspace_id');
        });

        Schema::table('user_tools', function (Blueprint $table) {
            $table->unique(['user_id', 'name']);
        });
    }

    public function down(): void
    {
        Schema::table('user_tools', function (Blueprint $table) {
            $table->dropUnique(['user_id', 'name']);
        });

        Schema::rename('user_tools', 'workspace_tools');

        Schema::table('workspace_tools', function (Blueprint $table) {
            $table->string('workspace_id', 30)->nullable()->after('id');
            $table->unique(['workspace_id', 'name']);
            $table->index('user_id');
            $table->foreign('workspace_id')->references('id')->on('workspaces')->cascadeOnDelete();
        });
    }
};
