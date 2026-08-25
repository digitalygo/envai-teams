<?php

use App\Console\Commands\DispatchImageGenerationPolling;
use App\Console\Commands\PruneExpiredArtifacts;
use App\Console\Commands\RefreshImageRoutingSnapshots;
use App\Console\Commands\SyncApiKeyDenyList;
use App\Jobs\PruneChatContexts;
use App\Jobs\PruneChatEvents;
use Illuminate\Foundation\Inspiring;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\Schedule;

Artisan::command('inspire', function () {
    $this->comment(Inspiring::quote());
})->purpose('Display an inspiring quote');

Schedule::command(PruneExpiredArtifacts::class)->hourly();
Schedule::job(PruneChatEvents::class)->daily()->withoutOverlapping();
Schedule::job(PruneChatContexts::class)->daily()->withoutOverlapping();
Schedule::command(DispatchImageGenerationPolling::class)->everyMinute();
Schedule::command(RefreshImageRoutingSnapshots::class)->everyMinute()->withoutOverlapping();
Schedule::command(SyncApiKeyDenyList::class)->everyMinute()->withoutOverlapping();
