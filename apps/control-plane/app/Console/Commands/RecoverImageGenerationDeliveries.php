<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Jobs\AI\DeliverImageGenerationWebhook;
use App\Jobs\AI\PollImageGenerationRequest;
use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\ClientWebhookDeliveryStatus;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Console\Command;

final class RecoverImageGenerationDeliveries extends Command
{
    protected $signature = 'envai:recover-image-generation-deliveries';

    protected $description = 'Redispatch pending or failed image generation deliveries for active generations.';

    public function handle(): int
    {
        $staleAttempting = now()->subSeconds(60);

        $requestIds = ImageGenerationDeliveryEvent::query()
            ->where(function ($query) use ($staleAttempting): void {
                $query
                    ->whereIn('status', [
                        ClientWebhookDeliveryStatus::Pending->value,
                        ClientWebhookDeliveryStatus::Failed->value,
                        ClientWebhookDeliveryStatus::GivingUp->value,
                    ])
                    ->orWhere(function ($sub) use ($staleAttempting): void {
                        $sub->where('status', ClientWebhookDeliveryStatus::Attempting->value)
                            ->where('last_attempt_at', '<', $staleAttempting);
                    });
            })
            ->whereHas('request', fn ($query) => $query->whereRaw('image_generation_requests.expires_at > clock_timestamp()'))
            ->orderBy('updated_at')
            ->limit(100)
            ->pluck('request_id')
            ->unique();

        foreach ($requestIds as $requestId) {
            DeliverImageGenerationWebhook::dispatch((string) $requestId);
        }

        $this->info(sprintf('Redispatched %d pending image generation delivery(ies).', $requestIds->count()));

        $terminalAttempts = $this->recoverTerminalAttempts();

        $this->info(sprintf('Redispatched %d terminal attempt projection(s).', $terminalAttempts));

        return self::SUCCESS;
    }

    private function recoverTerminalAttempts(): int
    {
        $requestIds = ImageGenerationRequestRecord::query()
            ->whereRaw('expires_at > clock_timestamp()')
            ->whereNotNull('current_attempt_id')
            ->whereNotIn('status', [
                GenerationStatus::Succeeded->value,
                GenerationStatus::Failed->value,
                GenerationStatus::Cancelled->value,
            ])
            ->whereExists(function ($sub): void {
                $sub->selectRaw('1')
                    ->from('image_generation_attempts')
                    ->whereColumn('image_generation_attempts.id', 'image_generation_requests.current_attempt_id')
                    ->whereIn('image_generation_attempts.status', [
                        GenerationStatus::Succeeded->value,
                        GenerationStatus::Failed->value,
                        GenerationStatus::Cancelled->value,
                    ])
                    ->whereNull('image_generation_attempts.superseded_at');
            })
            ->orderBy('updated_at')
            ->limit(100)
            ->pluck('id');

        foreach ($requestIds as $requestId) {
            PollImageGenerationRequest::dispatch((string) $requestId);
        }

        return $requestIds->count();
    }
}
