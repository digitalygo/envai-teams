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
        DB::transaction(function (): void {
            $this->guardAgainstDuplicateNormalizedEmails();

            Schema::table('users', function (Blueprint $table): void {
                $table->boolean('is_super_admin')->default(false);
            });

            DB::statement('CREATE UNIQUE INDEX users_email_normalized_unique ON users (lower(btrim(email)))');
        });
    }

    public function down(): void
    {
        DB::transaction(function (): void {
            DB::statement('DROP INDEX IF EXISTS users_email_normalized_unique');

            Schema::table('users', function (Blueprint $table): void {
                $table->dropColumn('is_super_admin');
            });
        });
    }

    private function guardAgainstDuplicateNormalizedEmails(): void
    {
        $duplicate = DB::table('users')
            ->selectRaw('lower(btrim(email)) as normalized_email')
            ->groupByRaw('lower(btrim(email))')
            ->havingRaw('count(*) > 1')
            ->first();

        if ($duplicate !== null) {
            throw new RuntimeException('Cannot add case-insensitive email uniqueness because users contain duplicate normalized email addresses. Resolve the duplicates before running this migration.');
        }
    }
};
