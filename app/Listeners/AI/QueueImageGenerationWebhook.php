<?php

declare(strict_types=1);

namespace App\Listeners\AI;

use App\Events\AI\ImageGenerationFinalized;
use App\Jobs\AI\DeliverImageGenerationWebhook;

final readonly class QueueImageGenerationWebhook
{
    public function handle(ImageGenerationFinalized $event): void
    {
        DeliverImageGenerationWebhook::dispatch($event->requestId);
    }
}
