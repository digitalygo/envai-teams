<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Models\ApiKey;
use Illuminate\Console\Command;
use Illuminate\Support\Facades\Redis;

final class SyncApiKeyDenyList extends Command
{
    protected $signature = 'api-keys:sync-deny-list';

    protected $description = 'Reconcile the Redis api key denylist set with revoked api keys in Postgres.';

    public function handle(): int
    {
        $denyListKey = (string) config('envai.api_keys.deny_list.key');
        $connection = Redis::connection((string) config('envai.api_keys.deny_list.connection'));

        $revokedJtis = ApiKey::query()
            ->whereNotNull('revoked_at')
            ->pluck('id')
            ->all();
        $storedJtis = array_map('strval', $connection->smembers($denyListKey));

        $toAdd = array_values(array_diff($revokedJtis, $storedJtis));
        $toRemove = array_values(array_diff($storedJtis, $revokedJtis));

        if ($toAdd !== []) {
            $connection->sadd($denyListKey, ...$toAdd);
        }

        if ($toRemove !== []) {
            $connection->srem($denyListKey, ...$toRemove);
        }

        $this->info('Api key denylist reconciled.');

        return self::SUCCESS;
    }
}
