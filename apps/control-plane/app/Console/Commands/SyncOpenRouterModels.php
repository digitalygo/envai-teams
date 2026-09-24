<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Services\ModelCatalog\Data\ModelCatalogSnapshot;
use App\Services\ModelCatalog\Exceptions\ModelCatalogSyncException;
use App\Services\ModelCatalog\ModelCatalogReconciler;
use App\Services\ModelCatalog\ModelCatalogSnapshotFactory;
use App\Services\ModelCatalog\OpenRouterModelCatalogClient;
use Illuminate\Console\Command;
use Throwable;

final class SyncOpenRouterModels extends Command
{
    protected $signature = 'models:sync-openrouter';

    protected $description = 'Synchronize the LLM catalog from the account-scoped OpenRouter model list.';

    public function handle(): int
    {
        $client = OpenRouterModelCatalogClient::fromConfig();
        $factory = new ModelCatalogSnapshotFactory;
        $reconciler = ModelCatalogReconciler::fromConfig();

        try {
            $result = $reconciler->reconcile(
                fn (): ModelCatalogSnapshot => $factory->create($client->fetch()),
                fn (): ModelCatalogSnapshot => $factory->create($client->fetch()),
            );
        } catch (ModelCatalogSyncException $exception) {
            $this->error('Model catalog sync failed: '.$exception->getMessage());

            return self::FAILURE;
        } catch (Throwable) {
            $this->error('Model catalog sync failed.');

            return self::FAILURE;
        }

        if ($result->overlapping) {
            $this->info('Model catalog sync is already running.');

            return self::SUCCESS;
        }

        $this->info(sprintf(
            'Model catalog synced: %d created, %d updated, %d upstream unavailable.',
            $result->created,
            $result->updated,
            $result->unavailable,
        ));

        return self::SUCCESS;
    }
}
