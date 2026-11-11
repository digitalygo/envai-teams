<?php

declare(strict_types=1);

namespace Database\Seeders;

use App\Enums\PrincipalKind;
use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\Company;
use App\Models\LlmModel;
use App\Models\Project;
use App\Models\Team;
use App\Models\Workspace;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\VerifiedTopup;
use App\Services\Billing\ModelCostMedianService;
use App\Services\Billing\TopupPricing;
use App\Services\Tenancy\ProjectContext;
use App\Services\Wiki\OperationService;
use Illuminate\Database\Seeder;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use RuntimeException;

final class BillingCrossPlaneEnv101Seeder extends Seeder
{
    public function run(): void
    {
        if (getenv('ENV101_BILLING_CROSSPLANE') !== '1') {
            return;
        }

        if (! app()->environment(['local', 'testing'])) {
            return;
        }

        $statePath = getenv('ENV101_BILLING_FIXTURE_STATE');

        if (! is_string($statePath) || $statePath === '') {
            throw new RuntimeException('The ENV101 billing fixture guards are incomplete.');
        }

        $this->assertFixtureStatePath($statePath);
        $stateFile = $this->createStateFile($statePath);
        $complete = false;

        try {
            $this->assertFixtureDatabase();
            $models = $this->models();
            $tenants = [];

            foreach (['classification', 'reclassification', 'turn', 'unknown', 'release', 'duplicate', 'replay', 'invalid', 'other'] as $name) {
                $tenants[$name] = $this->tenant($name);
            }

            $this->writeState($stateFile, [
                'models' => $models,
                'tenants' => $tenants,
            ]);
            $complete = true;
        } finally {
            fclose($stateFile);

            if (! $complete) {
                @unlink($statePath);
            }
        }
    }

    private function models(): array
    {
        $suffix = (string) Str::ulid();
        $fallback = $this->model('openrouter/env101-'.$suffix.'-fallback', ['prompt' => '0.000001', 'completion' => '0.000002']);
        $median = $this->model('openrouter/env101-'.$suffix.'-median', ['prompt' => '0.000001', 'completion' => '0.000002']);
        $priced = $this->model('openrouter/env101-'.$suffix.'-priced', ['prompt' => '0.000001', 'completion' => '0.000002', 'request' => '0.001']);
        $unknown = $this->model('openrouter/env101-'.$suffix.'-unknown', ['prompt' => '0.000001', 'completion' => '0.000002', 'request' => '0.001']);
        $this->seedMedians([
            $median->getKey() => '0.010000000000',
            $priced->getKey() => '0.001000000000',
            $unknown->getKey() => '0.010000000000',
        ]);

        return [
            'fallback' => (string) $fallback->getKey(),
            'median' => (string) $median->getKey(),
            'priced' => (string) $priced->getKey(),
            'unknown' => (string) $unknown->getKey(),
            'max_tokens' => 100,
            'fallback_amount' => '1.000000000000',
            'median_amount' => '0.010000000000',
            'priced_amount' => '0.001000000000',
            'unknown_amount' => '0.010000000000',
        ];
    }

    private function model(string $id, array $pricing): LlmModel
    {
        return LlmModel::factory()->create([
            'id' => $id,
            'provider' => 'openrouter',
            'context_length' => 1000,
            'max_completion_tokens' => 100,
            'pricing' => $pricing,
            'upstream_available' => true,
        ]);
    }

    private function seedMedians(array $medians): void
    {
        $service = app(ModelCostMedianService::class);
        $store = Cache::store('database');
        $payload = $store->get($service->cacheKey());
        $values = is_array($payload) && is_array($payload['medians'] ?? null) ? $payload['medians'] : [];
        $values = [...$values, ...$medians];
        $expiresAt = now()->addHours(max(1, (int) config('billing.estimation.cache_ttl_hours', 6)));

        $store->put($service->cacheKey(), [
            'version' => (int) config('billing.estimation.cache_version', 1),
            'computed_at' => now()->toIso8601String(),
            'expires_at' => $expiresAt->toIso8601String(),
            'medians' => $values,
        ], $expiresAt);
    }

    private function tenant(string $name): array
    {
        $company = Company::factory()->create(['created_by_user_id' => null]);
        $project = Project::factory()->create(['company_id' => $company->getKey()]);
        $apiKey = ApiKey::factory()->create(['project_id' => $project->getKey()]);
        $workspace = Workspace::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => null,
        ]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $team->getKey(),
            'created_by_user_id' => null,
        ]);
        $turnId = 'turn_'.(string) Str::ulid();
        $turnClaim = 'claim_'.(string) Str::ulid();

        DB::table('execution_turn_journal')->insert([
            'turn_id' => $turnId,
            'project_id' => $project->getKey(),
            'api_key_id' => $apiKey->getKey(),
            'actor_user_id' => null,
            'chat_id' => $chat->getKey(),
            'workspace_id' => $workspace->getKey(),
            'team_id' => $team->getKey(),
            'status' => 'running',
            'claim_token' => $turnClaim,
            'fence' => 2,
            'lease_expires_at' => now()->addMinutes(10),
            'started_at' => now(),
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        $context = app(ProjectContext::class);
        $context->initialize(PrincipalKind::ProjectKey, (string) $project->getKey(), (string) $apiKey->getKey(), null);
        $operation = app(OperationService::class)->accept(
            $workspace,
            'inbox',
            'https://hooks.example.test/env101-billing',
            'env101-billing-'.$name,
            $context,
        );
        $wikiClaim = 'claim_'.(string) Str::ulid();
        $operation->update([
            'status' => 'running',
            'claim_token' => $wikiClaim,
            'fence' => 3,
            'phase' => 'inbox',
            'lease_expires_at' => now()->addMinutes(10),
            'phase_results' => ['inbox' => ['status' => 'running', 'snapshot_at' => now()->toIso8601String()]],
        ]);

        $this->credit($company);

        return [
            'company_id' => (string) $company->getKey(),
            'project_id' => (string) $project->getKey(),
            'api_key_id' => (string) $apiKey->getKey(),
            'workspace_id' => (string) $workspace->getKey(),
            'team_id' => (string) $team->getKey(),
            'chat_id' => (string) $chat->getKey(),
            'turn_id' => $turnId,
            'turn_claim_token' => $turnClaim,
            'turn_fence' => 2,
            'wiki_operation_id' => (string) $operation->getKey(),
            'wiki_claim_token' => $wikiClaim,
            'wiki_fence' => 3,
        ];
    }

    private function credit(Company $company): void
    {
        $quote = app(TopupPricing::class)->quote('100.00');
        $id = (string) Str::ulid();

        app(BillingLedger::class)->creditTopup(new VerifiedTopup(
            (string) $company->getKey(),
            'EUR',
            $quote->creditAmount,
            $quote->feeAmount,
            $quote->amountBeforeTax,
            null,
            null,
            $quote->creditMinor,
            $quote->feeMinor,
            $quote->amountBeforeTaxMinor,
            null,
            null,
            (int) config('billing.topup.fee_basis_points'),
            (string) config('billing.topup.fee_policy_version'),
            null,
            'stripe_tax_pending',
            'cs_test_'.$id,
            'pi_test_'.$id,
            null,
            false,
            'topup:'.$id,
            null,
            null,
        ));
    }

    private function assertFixtureDatabase(): void
    {
        $database = config('database.connections.pgsql');
        $hasDatabaseUrlOverride = false;

        foreach (['DB_URL', 'DATABASE_URL'] as $name) {
            $processValue = getenv($name);
            $hasDatabaseUrlOverride = $hasDatabaseUrlOverride
                || (is_string($processValue) && $processValue !== '')
                || (is_string($_ENV[$name] ?? null) && $_ENV[$name] !== '')
                || (is_string($_SERVER[$name] ?? null) && $_SERVER[$name] !== '');
        }

        $configCacheValue = getenv('APP_CONFIG_CACHE');
        $hasConfigCacheOverride = (is_string($configCacheValue) && $configCacheValue !== '')
            || (is_string($_ENV['APP_CONFIG_CACHE'] ?? null) && $_ENV['APP_CONFIG_CACHE'] !== '')
            || (is_string($_SERVER['APP_CONFIG_CACHE'] ?? null) && $_SERVER['APP_CONFIG_CACHE'] !== '');

        if (app()->configurationIsCached()
            || $hasConfigCacheOverride
            || $hasDatabaseUrlOverride
            || DB::getDefaultConnection() !== 'pgsql'
            || ! is_array($database)
            || ($database['driver'] ?? null) !== 'pgsql'
            || ($database['database'] ?? null) !== 'testing'
            || ($database['host'] ?? null) !== 'pgsql'
            || (string) ($database['port'] ?? '') !== '5432'
            || (($database['url'] ?? null) !== null && ($database['url'] ?? null) !== '')
            || config('cache.default') !== 'database') {
            throw new RuntimeException('The ENV101 billing fixture requires the exact disposable database target.');
        }

        $connection = DB::connection('pgsql');
        $resolvedDatabase = $connection->selectOne('select current_database() as database');

        if ($connection->getConfig('driver') !== 'pgsql'
            || $connection->getConfig('host') !== 'pgsql'
            || (string) $connection->getConfig('port') !== '5432'
            || ($connection->getConfig('url') !== null && $connection->getConfig('url') !== '')
            || $connection->getDatabaseName() !== 'testing'
            || ($resolvedDatabase?->database ?? null) !== 'testing') {
            throw new RuntimeException('The ENV101 billing fixture requires the exact disposable database target.');
        }
    }

    private function assertFixtureStatePath(string $path): void
    {
        $directory = dirname($path);
        $evidenceDirectory = dirname($directory);
        $runDirectoryName = basename($directory);
        $directoryStat = @lstat($directory);
        $evidenceStat = @lstat($evidenceDirectory);

        if (! str_starts_with($path, DIRECTORY_SEPARATOR)
            || basename($path) !== 'state.json'
            || basename($evidenceDirectory) !== 'evidence'
            || preg_match('/^env101-billing-crossplane-\d{14}_[a-f0-9]{8}$/D', $runDirectoryName) !== 1
            || ! is_array($directoryStat)
            || ($directoryStat['mode'] & 0170000) !== 0040000
            || ($directoryStat['mode'] & 0777) !== 0700
            || ! is_array($evidenceStat)
            || ($evidenceStat['mode'] & 0170000) !== 0040000
            || realpath($directory) !== $directory
            || realpath($evidenceDirectory) !== $evidenceDirectory
            || @lstat($path) !== false) {
            throw new RuntimeException('The ENV101 billing fixture state path must be a new file in a private per-run evidence directory.');
        }
    }

    private function createStateFile(string $path): mixed
    {
        $stream = @fopen($path, 'x');

        if ($stream === false) {
            throw new RuntimeException('The ENV101 billing fixture state could not be created exclusively.');
        }

        if (! chmod($path, 0600)) {
            fclose($stream);
            @unlink($path);
            throw new RuntimeException('The ENV101 billing fixture state could not be made private.');
        }

        $stat = fstat($stream);

        if (! is_array($stat) || ($stat['mode'] & 0170000) !== 0100000 || ($stat['mode'] & 0777) !== 0600) {
            fclose($stream);
            @unlink($path);
            throw new RuntimeException('The ENV101 billing fixture state is not a private regular file.');
        }

        return $stream;
    }

    private function writeState(mixed $stream, array $state): void
    {
        $encoded = json_encode($state, JSON_THROW_ON_ERROR);
        $length = strlen($encoded);
        $written = 0;

        while ($written < $length) {
            $count = fwrite($stream, substr($encoded, $written));

            if ($count === false || $count === 0) {
                throw new RuntimeException('The ENV101 billing fixture state could not be written.');
            }

            $written += $count;
        }

        if (! fflush($stream)) {
            throw new RuntimeException('The ENV101 billing fixture state could not be flushed.');
        }
    }
}
