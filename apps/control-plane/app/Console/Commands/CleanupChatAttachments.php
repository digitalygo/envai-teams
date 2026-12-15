<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Models\ChatAttachment;
use App\Services\ChatAttachments\AcceptedInputStore;
use App\Services\ChatAttachments\AttachmentService;
use App\Services\ChatAttachments\ProtectedOcrAttemptService;
use Illuminate\Console\Command;
use Illuminate\Support\Facades\DB;

final class CleanupChatAttachments extends Command
{
    protected $signature = 'chat-attachments:cleanup';

    protected $description = 'Withdraw expired chat attachments and retry private object cleanup';

    public function handle(): int
    {
        $this->pruneReceipts();
        ChatAttachment::query()->where('lifecycle', '!=', 'deleted')->where(fn ($query) => $query->where('expires_at', '<=', now())->orWhere('lifecycle', 'deleting'))->orderBy('id')->chunkById(100, function ($sources): void {
            foreach ($sources as $source) {
                try {
                    app(AttachmentService::class)->remove($source);
                } catch (\Throwable) {
                    $this->warn('attachment_cleanup_pending');
                }
            }
        });
        $this->pruneInputs();

        return self::SUCCESS;
    }

    private function pruneReceipts(): void
    {
        try {
            app(ProtectedOcrAttemptService::class)->pruneExpired();
        } catch (\Throwable) {
            $this->warn('protected_ocr_receipt_cleanup_pending');
        }
    }

    private function pruneInputs(): void
    {
        DB::table('chat_message_inputs')->where(function ($query): void {
            $query->where('snapshot_state', 'deleting')->orWhere(function ($query): void {
                $query->whereIn('snapshot_state', ['pending', 'ready'])->where(function ($query): void {
                    $query->where(function ($query): void {
                        $query->whereNull('accepted_at')->whereRaw("created_at + draft_retention_hours * INTERVAL '1 hour' <= clock_timestamp()");
                    })->orWhere(function ($query): void {
                        $query->whereNotNull('accepted_at')->whereRaw("accepted_at + retention_days * INTERVAL '1 day' <= clock_timestamp()");
                    });
                });
            });
        })->orderBy('id')->chunkById(100, function ($rows): void {
            foreach ($rows as $row) {
                try {
                    app(AcceptedInputStore::class)->prune((string) $row->id);
                } catch (\Throwable) {
                    $this->warn('attachment_input_cleanup_pending');
                }
            }
        });
    }
}
