<?php

use App\Console\Commands\ComputeModelMedians;
use App\Console\Commands\DispatchImageGenerationPolling;
use App\Console\Commands\PruneExpiredArtifacts;
use App\Console\Commands\ReclaimMediaStorageObjects;
use App\Console\Commands\RecoverImageGenerationDeliveries;
use App\Console\Commands\RecoverProviderWebhookEvents;
use App\Console\Commands\RecoverWikiConversions;
use App\Console\Commands\RecoverWikiWork;
use App\Console\Commands\RefreshImageRoutingSnapshots;
use App\Console\Commands\ScanDueChatCrons;
use App\Console\Commands\SyncApiKeyDenyList;
use App\Console\Commands\SyncOpenRouterModels;
use App\Jobs\ProcessContentCleanup;
use App\Jobs\PruneChatContexts;
use App\Jobs\PruneChatEvents;
use App\Jobs\PrunePiiDictionaries;
use Illuminate\Foundation\Inspiring;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\Schedule;

Artisan::command('inspire', function () {
    $this->comment(Inspiring::quote());
})->purpose('Display an inspiring quote');

Schedule::command(PruneExpiredArtifacts::class)->everyMinute()->withoutOverlapping(10);
Schedule::command(ReclaimMediaStorageObjects::class)->everyMinute()->withoutOverlapping((int) config('envai.media.journal_reclaim_overlap_minutes', 30));
Schedule::command(RecoverImageGenerationDeliveries::class)->everyMinute()->withoutOverlapping(10);
Schedule::command(RecoverProviderWebhookEvents::class)->everyMinute()->withoutOverlapping(10);
Schedule::job(PruneChatEvents::class)->daily()->withoutOverlapping();
Schedule::job(PruneChatContexts::class)->daily()->withoutOverlapping();
Schedule::job(PrunePiiDictionaries::class)->daily()->withoutOverlapping();
Schedule::job(ProcessContentCleanup::class)->everyMinute()->withoutOverlapping(10);
Schedule::command(DispatchImageGenerationPolling::class)->everyMinute();
Schedule::command(RefreshImageRoutingSnapshots::class)->everyMinute()->withoutOverlapping();
Schedule::command(SyncApiKeyDenyList::class)->everyMinute()->withoutOverlapping();
Schedule::command(SyncOpenRouterModels::class)->hourly()->onOneServer()->withoutOverlapping(10);
Schedule::command(ComputeModelMedians::class)->everySixHours()->onOneServer()->withoutOverlapping();
Schedule::command(ScanDueChatCrons::class)->everyMinute()->onOneServer()->withoutOverlapping(5);
Schedule::command(RecoverWikiWork::class)->everyMinute()->withoutOverlapping(10);
Schedule::command(RecoverWikiConversions::class)->everyMinute()->withoutOverlapping(10);
Schedule::command('wiki:prune-conversion-spools')->daily()->withoutOverlapping(60);
Schedule::command('chat-attachments:cleanup')->everyTenMinutes()->withoutOverlapping(10);

Schedule::command('security:refresh-disposable-email-domains')->dailyAt('03:17')->onOneServer()->withoutOverlapping(10);
