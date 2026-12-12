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
        Schema::table('pii_dictionary_scopes', function (Blueprint $table): void {
            $table->boolean('pin_required')->default(false)->after('revision');
        });
    }

    public function down(): void
    {
        DB::transaction(function (): void {
            $pinnedCount = DB::table('pii_dictionary_scopes')->where('pin_required', true)->count();

            if ($pinnedCount > 0) {
                throw new RuntimeException(sprintf('PII dictionary pin-required rollback preflight failed and no schema was changed: pii_dictionary_scopes has %d row(s) with pin_required=true.', $pinnedCount));
            }

            Schema::table('pii_dictionary_scopes', function (Blueprint $table): void {
                $table->dropColumn('pin_required');
            });
        });
    }
};
