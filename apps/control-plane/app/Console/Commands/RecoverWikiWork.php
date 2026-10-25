<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Jobs\Wiki\DeliverWikiWebhook;
use App\Models\WikiMutationIntent;
use App\Models\WikiUploadIntent;
use App\Models\WikiWebhookEvent;
use App\Services\Wiki\ArtifactService;
use App\Services\Wiki\SourceUploadService;
use Illuminate\Console\Command;
use Throwable;

final class RecoverWikiWork extends Command
{
    protected $signature = 'wiki:recover-work';

    protected $description = 'Recover durable wiki uploads, catalog references and event deliveries';

    public function handle(SourceUploadService $uploads, ArtifactService $artifacts): int
    {
        if (! config('wiki.enabled', false)) {
            return self::SUCCESS;
        }
        WikiUploadIntent::query()->whereIn('status', ['prepared', 'stored'])->where('created_at', '<', now()->subMinutes(2))->orderBy('id')->chunkById(100, function ($intents) use ($uploads): void {
            foreach ($intents as $intent) {
                try {
                    $uploads->recover($intent);
                } catch (Throwable) {
                    $intent->update(['error_code' => 'upload_recovery_pending']);
                }
            }
        });
        WikiMutationIntent::query()->whereIn('kind', ['artifact_create', 'artifact_update', 'artifact_delete'])->whereIn('status', ['queued', 'applying', 'outcome_unknown'])->orderBy('id')->chunkById(100, function ($intents) use ($artifacts): void {
            foreach ($intents as $intent) {
                try {
                    $artifacts->reconcile($intent->id);
                } catch (Throwable) {
                    $intent->update(['error_code' => 'artifact_projection_pending']);
                }
            }
        });
        WikiMutationIntent::query()->where('kind', 'artifact_reference')->where('status', 'queued')->orderBy('id')->chunkById(100, function ($intents) use ($artifacts): void {
            foreach ($intents as $intent) {
                try {
                    $artifacts->applyReference($intent->id);
                } catch (Throwable) {
                    $intent->update(['error_code' => 'reference_recovery_pending']);
                }
            }
        });
        WikiWebhookEvent::query()->whereIn('delivery_status', ['pending', 'delivering'])->where(fn ($q) => $q->whereNull('next_attempt_at')->orWhere('next_attempt_at', '<=', now()))->orderBy('id')->chunkById(100, function ($events): void {
            foreach ($events as $event) {
                DeliverWikiWebhook::dispatch($event->id);
            }
        });

        return self::SUCCESS;
    }
}
