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
        Schema::table('chat_attachments', function (Blueprint $table): void {
            $table->string('mode')->nullable()->after('mime_type');
        });
        Schema::table('chat_message_inputs', function (Blueprint $table): void {
            $table->text('protected_payload')->nullable()->after('prepared_input');
            $table->unsignedSmallInteger('protected_payload_version')->nullable()->after('protected_payload');
        });
    }

    public function down(): void
    {
        $sealed = DB::table('chat_message_inputs')->whereNotNull('protected_payload')->orWhereNotNull('protected_payload_version')->exists();
        $protected = DB::table('chat_attachments')->where('mode', 'protected_text')->exists();
        if ($sealed || $protected) {
            throw new RuntimeException('Cannot remove protected text attachment support while sealed inputs or protected attachments exist.');
        }
        Schema::table('chat_message_inputs', function (Blueprint $table): void {
            $table->dropColumn(['protected_payload_version', 'protected_payload']);
        });
        Schema::table('chat_attachments', function (Blueprint $table): void {
            $table->dropColumn('mode');
        });
    }
};
