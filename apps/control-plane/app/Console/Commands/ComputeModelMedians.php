<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Services\Billing\ModelCostMedianService;
use Illuminate\Console\Command;
use Throwable;

final class ComputeModelMedians extends Command
{
    protected $signature = 'billing:compute-model-medians';

    protected $description = 'Refresh the shared per-model median cost cache used by LLM reservation holds';

    public function handle(ModelCostMedianService $medians): int
    {
        try {
            $computed = $medians->refresh();
        } catch (Throwable $exception) {
            $this->error('model median refresh failed: '.$exception::class);

            return self::FAILURE;
        }

        $this->info('model medians cached: '.count($computed));

        return self::SUCCESS;
    }
}
