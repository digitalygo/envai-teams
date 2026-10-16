<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Models\ChatAttachment;
use App\Services\ChatAttachments\AttachmentService;
use Illuminate\Console\Command;
use Illuminate\Support\Facades\DB;

final class CleanupChatAttachments extends Command
{
    protected $signature = 'chat-attachments:cleanup';

    protected $description = 'Withdraw expired chat attachments and retry private object cleanup';

    public function handle(): int
    {
        ChatAttachment::query()->where('lifecycle', '!=', 'deleted')->where(fn ($query) => $query->where('expires_at', '<=', now())->orWhere('lifecycle', 'deleting'))->orderBy('id')->chunkById(100, function ($sources): void {
            foreach ($sources as $source) {
                try {
                    app(AttachmentService::class)->remove($source);
                } catch (\Throwable) {
                    $this->warn('attachment_cleanup_pending');
                }
            }
        });
        DB::table('chat_message_inputs')->whereNull('accepted_at')->where('updated_at', '<', now()->subHours((int) config('chat_attachments.draft_retention_hours')))->delete();
        DB::table('chat_message_inputs')->whereNotNull('accepted_at')->where('updated_at', '<', now()->subDays((int) config('chat_attachments.retention_days')))->delete();

        return self::SUCCESS;
    }
}
