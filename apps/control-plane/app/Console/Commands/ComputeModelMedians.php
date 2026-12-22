<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Services\Billing\ModelCostEstimateService;
use App\Services\Billing\ModelCostMedianService;
use Illuminate\Console\Command;
use Throwable;

final class ComputeModelMedians extends Command
{
    protected $signature = 'billing:compute-model-medians';

    protected $description = 'Refresh the shared LLM model cost estimate and legacy median caches';

    public function handle(ModelCostMedianService $medians, ModelCostEstimateService $estimates): int
    {
        try {
            $computed = $medians->refresh();
            $estimated = $estimates->refresh(strictPublication: true);
        } catch (Throwable $exception) {
            $this->error('model median refresh failed: '.$exception::class);

            return self::FAILURE;
        }

        $this->info('model medians cached: '.count($computed));
        $this->info('model estimates cached: '.count($estimated));

        return self::SUCCESS;
    }
}
