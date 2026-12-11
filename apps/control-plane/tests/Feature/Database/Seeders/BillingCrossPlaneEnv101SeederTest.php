<?php

declare(strict_types=1);

use App\Services\Billing\ModelCostMedianService;
use App\Services\Tenancy\ProjectContext;
use Database\Seeders\BillingCrossPlaneEnv101Seeder;
use Illuminate\Database\Connection;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;

function env101BillingSeederNames(): array
{
    return [
        'ENV101_BILLING_CROSSPLANE',
        'ENV101_BILLING_EXPECTED_DATABASE',
        'ENV101_BILLING_EXPECTED_DB_HOST',
        'ENV101_BILLING_FIXTURE_STATE',
        'DB_URL',
        'DATABASE_URL',
        'APP_CONFIG_CACHE',
    ];
}

function env101BillingSeederSnapshot(array $names): array
{
    $process = [];

    foreach ($names as $name) {
        $value = getenv($name);
        $process[$name] = $value === false ? null : $value;
    }

    return [
        'process' => $process,
        'environment' => array_intersect_key($_ENV, array_fill_keys($names, true)),
        'server' => array_intersect_key($_SERVER, array_fill_keys($names, true)),
    ];
}

function env101BillingSeederApply(array $values): void
{
    foreach ($values as $name => $value) {
        if ($value === null) {
            putenv($name);
            unset($_ENV[$name], $_SERVER[$name]);

            continue;
        }

        putenv($name.'='.$value);
        $_ENV[$name] = $value;
        $_SERVER[$name] = $value;
    }
}

function env101BillingSeederRestore(array $snapshot): void
{
    env101BillingSeederApply($snapshot['process']);

    foreach (array_keys($snapshot['process']) as $name) {
        if (array_key_exists($name, $snapshot['environment'])) {
            $_ENV[$name] = $snapshot['environment'][$name];
        } else {
            unset($_ENV[$name]);
        }

        if (array_key_exists($name, $snapshot['server'])) {
            $_SERVER[$name] = $snapshot['server'][$name];
        } else {
            unset($_SERVER[$name]);
        }
    }
}

function env101BillingSeederDefaults(): array
{
    $root = sys_get_temp_dir().'/envai-env101-seeder-'.bin2hex(random_bytes(8));
    $evidence = $root.'/evidence';
    $runDirectory = $evidence.'/env101-billing-crossplane-'.gmdate('YmdHis').'_'.bin2hex(random_bytes(4));

    if (! mkdir($runDirectory, 0700, true)) {
        throw new RuntimeException('The ENV101 billing seeder test evidence directory could not be created.');
    }

    chmod($root, 0700);
    chmod($evidence, 0700);
    chmod($runDirectory, 0700);

    return [
        'ENV101_BILLING_CROSSPLANE' => '1',
        'ENV101_BILLING_EXPECTED_DATABASE' => 'testing',
        'ENV101_BILLING_EXPECTED_DB_HOST' => 'pgsql',
        'ENV101_BILLING_FIXTURE_STATE' => $runDirectory.'/state.json',
    ];
}

function env101BillingSeederCleanup(array $values): void
{
    $statePath = $values['ENV101_BILLING_FIXTURE_STATE'];
    $runDirectory = dirname($statePath);
    $evidenceDirectory = dirname($runDirectory);
    $root = dirname($evidenceDirectory);

    if (is_link($statePath) || is_file($statePath)) {
        unlink($statePath);
    }

    foreach ([$runDirectory, $evidenceDirectory, $root] as $directory) {
        if (is_dir($directory)) {
            rmdir($directory);
        }
    }
}

function env101BillingSeederConfigSnapshot(): array
{
    return [
        'database.default' => config('database.default'),
        'database.connections.pgsql.driver' => config('database.connections.pgsql.driver'),
        'database.connections.pgsql.database' => config('database.connections.pgsql.database'),
        'database.connections.pgsql.host' => config('database.connections.pgsql.host'),
        'database.connections.pgsql.port' => config('database.connections.pgsql.port'),
        'database.connections.pgsql.url' => config('database.connections.pgsql.url'),
        'cache.default' => config('cache.default'),
        'billing.enabled' => config('billing.enabled'),
        'billing_payments.enabled' => config('billing_payments.enabled'),
    ];
}

function env101BillingSeederRestoreConfig(array $snapshot): void
{
    config($snapshot);
}

function env101BillingSeederTargetConfig(array $overrides = []): array
{
    return [
        'database.default' => 'pgsql',
        'database.connections.pgsql.driver' => 'pgsql',
        'database.connections.pgsql.database' => 'testing',
        'database.connections.pgsql.host' => 'pgsql',
        'database.connections.pgsql.port' => '5432',
        'database.connections.pgsql.url' => null,
        'cache.default' => 'database',
        ...$overrides,
    ];
}

function env101BillingSeederWithHost(Connection $connection, string $host, Closure $callback): mixed
{
    if ($connection->getDatabaseName() !== 'testing' || $connection->selectOne('select current_database() as database')?->database !== 'testing') {
        throw new RuntimeException('The fixture adapter requires the testing database.');
    }

    $property = new ReflectionProperty(Connection::class, 'config');
    $original = $property->getValue($connection);
    $property->setValue($connection, array_replace($original, ['host' => $host]));

    try {
        return $callback();
    } finally {
        $property->setValue($connection, $original);
    }
}

it('restores cached connection metadata and the transaction after callback failure', function (string $host): void {
    $connection = DB::connection('pgsql');
    $original = $connection->getConfig();
    $pdo = $connection->getPdo();
    $depth = $connection->transactionLevel();

    expect(fn () => env101BillingSeederWithHost($connection, $host, function () use ($connection, $host, $pdo, $depth): void {
        expect($connection->getConfig('host'))->toBe($host)
            ->and($connection->getPdo())->toBe($pdo)
            ->and($connection->transactionLevel())->toBe($depth);
        throw new RuntimeException('fixture callback failure');
    }))->toThrow(RuntimeException::class, 'fixture callback failure');

    expect(DB::connection('pgsql'))->toBe($connection)
        ->and($connection->getConfig())->toBe($original)
        ->and($connection->getPdo())->toBe($pdo)
        ->and($connection->transactionLevel())->toBe($depth);
})->with(['pgsql', '127.0.0.1']);

it('rejects a cached loopback host before writing the fixture despite valid global config', function (): void {
    $names = env101BillingSeederNames();
    $snapshot = env101BillingSeederSnapshot($names);
    $configSnapshot = env101BillingSeederConfigSnapshot();
    $values = env101BillingSeederDefaults();
    $connection = DB::connection('pgsql');
    $original = $connection->getConfig();
    $pdo = $connection->getPdo();
    $depth = $connection->transactionLevel();

    try {
        env101BillingSeederApply(array_replace(array_fill_keys($names, null), $values));
        config(env101BillingSeederTargetConfig());
        $before = DB::table('companies')->count();
        env101BillingSeederWithHost($connection, '127.0.0.1', function () use ($values, $before): void {
            expect(config('database.connections.pgsql.host'))->toBe('pgsql')
                ->and(DB::connection('pgsql')->getConfig('host'))->toBe('127.0.0.1');
            expect(fn () => app(BillingCrossPlaneEnv101Seeder::class)->run())
                ->toThrow(RuntimeException::class, 'exact disposable database target');
            expect(DB::table('companies')->count())->toBe($before)
                ->and(file_exists($values['ENV101_BILLING_FIXTURE_STATE']))->toBeFalse();
        });
        expect(DB::connection('pgsql'))->toBe($connection)
            ->and($connection->getConfig())->toBe($original)
            ->and($connection->getPdo())->toBe($pdo)
            ->and($connection->transactionLevel())->toBe($depth);
    } finally {
        env101BillingSeederRestoreConfig($configSnapshot);
        env101BillingSeederRestore($snapshot);
        env101BillingSeederCleanup($values);
    }

    expect(env101BillingSeederSnapshot($names))->toBe($snapshot)
        ->and(env101BillingSeederConfigSnapshot())->toBe($configSnapshot);
});

it('does nothing without the explicit cross-plane opt in', function (): void {
    $names = env101BillingSeederNames();
    $snapshot = env101BillingSeederSnapshot($names);
    $values = env101BillingSeederDefaults();
    $values['ENV101_BILLING_CROSSPLANE'] = null;
    env101BillingSeederApply(array_replace(array_fill_keys($names, null), $values));

    try {
        app(BillingCrossPlaneEnv101Seeder::class)->run();
        expect(true)->toBeTrue();
    } finally {
        env101BillingSeederRestore($snapshot);
        env101BillingSeederCleanup($values);
    }
});

it('requires the fixture state path after the explicit opt in', function (): void {
    $names = env101BillingSeederNames();
    $snapshot = env101BillingSeederSnapshot($names);
    env101BillingSeederApply(array_replace(array_fill_keys($names, null), ['ENV101_BILLING_CROSSPLANE' => '1']));

    try {
        expect(fn () => app(BillingCrossPlaneEnv101Seeder::class)->run())
            ->toThrow(RuntimeException::class, 'guards are incomplete');
    } finally {
        env101BillingSeederRestore($snapshot);
    }
});

it('rejects a wrong database even when the caller expected database says testing', function (): void {
    $names = env101BillingSeederNames();
    $snapshot = env101BillingSeederSnapshot($names);
    $configSnapshot = env101BillingSeederConfigSnapshot();
    $values = env101BillingSeederDefaults();
    env101BillingSeederApply(array_replace(array_fill_keys($names, null), $values));
    config(env101BillingSeederTargetConfig(['database.connections.pgsql.database' => 'laravel']));

    try {
        expect(fn () => app(BillingCrossPlaneEnv101Seeder::class)->run())
            ->toThrow(RuntimeException::class, 'exact disposable database target');
    } finally {
        env101BillingSeederRestoreConfig($configSnapshot);
        env101BillingSeederRestore($snapshot);
        env101BillingSeederCleanup($values);
    }
});

it('rejects the resolved database when it differs from testing despite matching connection config', function (): void {
    $names = env101BillingSeederNames();
    $snapshot = env101BillingSeederSnapshot($names);
    $configSnapshot = env101BillingSeederConfigSnapshot();
    $values = env101BillingSeederDefaults();
    env101BillingSeederApply(array_replace(array_fill_keys($names, null), $values));
    config(env101BillingSeederTargetConfig());
    $connection = Mockery::mock(Connection::class);
    $connection->shouldReceive('selectOne')
        ->with('select current_database() as database')
        ->andReturn((object) ['database' => 'laravel']);
    $connection->shouldReceive('getConfig')->with('driver')->andReturn('pgsql');
    $connection->shouldReceive('getConfig')->with('host')->andReturn('pgsql');
    $connection->shouldReceive('getConfig')->with('port')->andReturn('5432');
    $connection->shouldReceive('getConfig')->with('url')->andReturn(null);
    $connection->shouldReceive('getDatabaseName')->andReturn('testing');
    DB::shouldReceive('getDefaultConnection')->andReturn('pgsql');
    DB::shouldReceive('connection')->with('pgsql')->andReturn($connection);

    try {
        expect(fn () => app(BillingCrossPlaneEnv101Seeder::class)->run())
            ->toThrow(RuntimeException::class, 'exact disposable database target');
    } finally {
        env101BillingSeederRestoreConfig($configSnapshot);
        env101BillingSeederRestore($snapshot);
        env101BillingSeederCleanup($values);
    }
});

it('rejects a wrong host even when the caller expected host says pgsql', function (): void {
    $names = env101BillingSeederNames();
    $snapshot = env101BillingSeederSnapshot($names);
    $configSnapshot = env101BillingSeederConfigSnapshot();
    $values = env101BillingSeederDefaults();
    env101BillingSeederApply(array_replace(array_fill_keys($names, null), $values));
    config(env101BillingSeederTargetConfig(['database.connections.pgsql.host' => 'postgres']));

    try {
        expect(fn () => app(BillingCrossPlaneEnv101Seeder::class)->run())
            ->toThrow(RuntimeException::class, 'exact disposable database target');
    } finally {
        env101BillingSeederRestoreConfig($configSnapshot);
        env101BillingSeederRestore($snapshot);
        env101BillingSeederCleanup($values);
    }
});

it('does nothing in production even when the cross-plane opt in is set', function (): void {
    $names = env101BillingSeederNames();
    $snapshot = env101BillingSeederSnapshot($names);
    $configSnapshot = env101BillingSeederConfigSnapshot();
    $originalEnvironment = app()->environment();
    $values = env101BillingSeederDefaults();
    env101BillingSeederApply(array_replace(array_fill_keys($names, null), $values));
    config(env101BillingSeederTargetConfig([
        'database.connections.pgsql.database' => 'laravel',
        'cache.default' => 'array',
    ]));
    app()->detectEnvironment(fn (): string => 'production');

    try {
        app(BillingCrossPlaneEnv101Seeder::class)->run();
        expect(true)->toBeTrue();
    } finally {
        app()->detectEnvironment(fn (): string => $originalEnvironment);
        env101BillingSeederRestoreConfig($configSnapshot);
        env101BillingSeederRestore($snapshot);
        env101BillingSeederCleanup($values);
    }
});

it('rejects database URL overrides despite the exact configured target', function (): void {
    $names = env101BillingSeederNames();
    $snapshot = env101BillingSeederSnapshot($names);
    $configSnapshot = env101BillingSeederConfigSnapshot();
    $values = env101BillingSeederDefaults();
    env101BillingSeederApply(array_replace(array_fill_keys($names, null), $values, ['DB_URL' => 'postgres://pgsql/laravel']));
    config(env101BillingSeederTargetConfig());

    try {
        expect(fn () => app(BillingCrossPlaneEnv101Seeder::class)->run())
            ->toThrow(RuntimeException::class, 'exact disposable database target');
    } finally {
        env101BillingSeederRestoreConfig($configSnapshot);
        env101BillingSeederRestore($snapshot);
        env101BillingSeederCleanup($values);
    }
});

it('rejects cached configuration even with the exact target settings', function (): void {
    $names = env101BillingSeederNames();
    $snapshot = env101BillingSeederSnapshot($names);
    $values = env101BillingSeederDefaults();
    $cachePath = dirname(dirname($values['ENV101_BILLING_FIXTURE_STATE'])).'/cached-config.php';
    file_put_contents($cachePath, '<?php return [];');
    env101BillingSeederApply(array_replace(array_fill_keys($names, null), $values, ['APP_CONFIG_CACHE' => $cachePath]));
    config(env101BillingSeederTargetConfig());

    try {
        expect(fn () => app(BillingCrossPlaneEnv101Seeder::class)->run())
            ->toThrow(RuntimeException::class, 'exact disposable database target');
    } finally {
        env101BillingSeederRestore($snapshot);
        unlink($cachePath);
        env101BillingSeederCleanup($values);
    }
});

it('rejects an existing regular fixture state file without overwriting it', function (): void {
    $names = env101BillingSeederNames();
    $snapshot = env101BillingSeederSnapshot($names);
    $values = env101BillingSeederDefaults();
    $statePath = $values['ENV101_BILLING_FIXTURE_STATE'];
    file_put_contents($statePath, 'preserve');
    env101BillingSeederApply(array_replace(array_fill_keys($names, null), $values));

    try {
        expect(fn () => app(BillingCrossPlaneEnv101Seeder::class)->run())
            ->toThrow(RuntimeException::class, 'new file in a private per-run evidence directory');
        expect(file_get_contents($statePath))->toBe('preserve');
    } finally {
        env101BillingSeederRestore($snapshot);
        env101BillingSeederCleanup($values);
    }
});

it('rejects a symlink fixture state path before writing state', function (): void {
    $names = env101BillingSeederNames();
    $snapshot = env101BillingSeederSnapshot($names);
    $values = env101BillingSeederDefaults();
    $targetPath = dirname(dirname($values['ENV101_BILLING_FIXTURE_STATE'])).'/outside-state.json';
    file_put_contents($targetPath, 'outside');
    symlink($targetPath, $values['ENV101_BILLING_FIXTURE_STATE']);
    env101BillingSeederApply(array_replace(array_fill_keys($names, null), $values));

    try {
        expect(fn () => app(BillingCrossPlaneEnv101Seeder::class)->run())
            ->toThrow(RuntimeException::class, 'new file in a private per-run evidence directory');
    } finally {
        env101BillingSeederRestore($snapshot);
        unlink($targetPath);
        env101BillingSeederCleanup($values);
    }
});

it('seeds the guarded cross-plane billing fixture with private scoped metadata', function (string $cachedHost): void {
    $names = env101BillingSeederNames();
    $environmentSnapshot = env101BillingSeederSnapshot($names);
    $configSnapshot = env101BillingSeederConfigSnapshot();
    $tenantNames = ['classification', 'reclassification', 'turn', 'unknown', 'release', 'duplicate', 'replay', 'invalid', 'other'];
    $tables = [
        'users',
        'companies',
        'projects',
        'api_keys',
        'workspaces',
        'teams',
        'agent_definitions',
        'chats',
        'execution_turn_journal',
        'wiki_workspace_state',
        'wiki_operations',
        'ai_usage_scopes',
        'models',
        'billing_wallets',
        'billing_topups',
        'billing_transactions',
    ];
    $values = env101BillingSeederDefaults();
    $statePath = $values['ENV101_BILLING_FIXTURE_STATE'];

    try {
        env101BillingSeederApply(array_replace(array_fill_keys($names, null), $values));
        config(env101BillingSeederTargetConfig([
            'billing.enabled' => true,
            'billing_payments.enabled' => false,
        ]));

        app()->forgetScopedInstances();
        expect(app(ProjectContext::class)->isResolved())->toBeFalse()
            ->and(app()->environment())->toBe('testing')
            ->and(app()->configurationIsCached())->toBeFalse()
            ->and(DB::getDefaultConnection())->toBe('pgsql')
            ->and(config('database.connections.pgsql.driver'))->toBe('pgsql')
            ->and(config('database.connections.pgsql.database'))->toBe('testing')
            ->and(config('database.connections.pgsql.host'))->toBe('pgsql')
            ->and((string) config('database.connections.pgsql.port'))->toBe('5432')
            ->and(config('database.connections.pgsql.url'))->toBeNull()
            ->and(getenv('DB_URL'))->toBeFalse()
            ->and(getenv('DATABASE_URL'))->toBeFalse()
            ->and(getenv('APP_CONFIG_CACHE'))->toBeFalse()
            ->and(config('billing.enabled'))->toBeTrue()
            ->and(config('billing_payments.enabled'))->toBeFalse()
            ->and(config('cache.default'))->toBe('database');

        $connection = DB::connection('pgsql');
        $resolvedDatabase = $connection->selectOne('select current_database() as database');
        expect($connection->getDatabaseName())->toBe('testing')
            ->and($resolvedDatabase?->database)->toBe('testing');

        $countsBefore = [];
        foreach ($tables as $table) {
            $countsBefore[$table] = DB::table($table)->count();
        }

        $userIdsBefore = DB::table('users')->orderBy('id')->pluck('id')->all();
        Http::fake();
        Queue::fake();

        $originalConnectionConfig = $connection->getConfig();
        $pdo = $connection->getPdo();
        $depth = $connection->transactionLevel();
        env101BillingSeederWithHost($connection, $cachedHost, function () use ($connection, $cachedHost, $pdo, $depth): void {
            expect($connection->getConfig('host'))->toBe($cachedHost);
            env101BillingSeederWithHost($connection, 'pgsql', fn () => app(BillingCrossPlaneEnv101Seeder::class)->run());
            expect($connection->getConfig('host'))->toBe($cachedHost)
                ->and($connection->getPdo())->toBe($pdo)
                ->and($connection->transactionLevel())->toBe($depth);
        });
        expect(DB::connection('pgsql'))->toBe($connection)
            ->and($connection->getConfig())->toBe($originalConnectionConfig)
            ->and($connection->getPdo())->toBe($pdo)
            ->and($connection->transactionLevel())->toBe($depth);

        expect(is_file($statePath))->toBeTrue()
            ->and(fileperms($statePath) & 0777)->toBe(0600)
            ->and(fileperms(dirname($statePath)) & 0777)->toBe(0700)
            ->and(fileperms(dirname(dirname($statePath))) & 0777)->toBe(0700)
            ->and(fileperms(dirname(dirname(dirname($statePath)))) & 0777)->toBe(0700);

        $encodedState = file_get_contents($statePath);
        $state = json_decode($encodedState, true, 512, JSON_THROW_ON_ERROR);
        $models = $state['models'];
        $tenants = $state['tenants'];

        expect(array_keys($state))->toBe(['models', 'tenants'])
            ->and(array_keys($models))->toBe([
                'fallback',
                'median',
                'priced',
                'unknown',
                'max_tokens',
                'fallback_amount',
                'median_amount',
                'priced_amount',
                'unknown_amount',
            ])
            ->and(array_keys($tenants))->toBe($tenantNames)
            ->and(count($tenants))->toBe(9)
            ->and($models['max_tokens'])->toBe(100)
            ->and($models['fallback_amount'])->toBe('1.000000000000')
            ->and($models['median_amount'])->toBe('0.010000000000')
            ->and($models['priced_amount'])->toBe('0.001000000000')
            ->and($models['unknown_amount'])->toBe('0.010000000000');

        foreach (['fallback', 'median', 'priced', 'unknown'] as $modelKey) {
            expect($models[$modelKey])->toStartWith('openrouter/env101-')
                ->and(DB::table('models')->where('id', $models[$modelKey])->exists())->toBeTrue();
        }

        expect(array_unique(array_values(array_intersect_key($models, array_flip(['fallback', 'median', 'priced', 'unknown'])))))
            ->toHaveCount(4);

        foreach (['token_hash', 'password', 'email', 'webhook_url', 'stripe_payment_intent_id', 'created_by_user_id'] as $privateField) {
            expect($encodedState)->not->toContain($privateField);
        }

        $resourceFields = [
            'company_id',
            'project_id',
            'api_key_id',
            'workspace_id',
            'team_id',
            'chat_id',
            'turn_id',
            'turn_claim_token',
            'turn_fence',
            'wiki_operation_id',
            'wiki_claim_token',
            'wiki_fence',
        ];
        $identityFields = ['company_id', 'project_id', 'api_key_id', 'workspace_id', 'team_id', 'chat_id', 'turn_id', 'wiki_operation_id'];
        $tenantIdentities = array_fill_keys($identityFields, []);
        $turnClaims = [];
        $wikiClaims = [];

        foreach ($tenants as $tenant) {
            expect(array_keys($tenant))->toBe($resourceFields)
                ->and($tenant['turn_fence'])->toBe(2)
                ->and($tenant['wiki_fence'])->toBe(3)
                ->and($tenant['turn_claim_token'])->toStartWith('claim_')
                ->and($tenant['wiki_claim_token'])->toStartWith('claim_');

            foreach ($identityFields as $field) {
                $tenantIdentities[$field][] = $tenant[$field];
            }

            $turnClaims[] = $tenant['turn_claim_token'];
            $wikiClaims[] = $tenant['wiki_claim_token'];

            $company = DB::table('companies')->where('id', $tenant['company_id'])->first();
            $project = DB::table('projects')->where('id', $tenant['project_id'])->first();
            $apiKey = DB::table('api_keys')->where('id', $tenant['api_key_id'])->first();
            $workspace = DB::table('workspaces')->where('id', $tenant['workspace_id'])->first();
            $team = DB::table('teams')->where('id', $tenant['team_id'])->first();
            expect($team)->not->toBeNull();
            $agent = DB::table('agent_definitions')->where('id', $team->orchestrator_id)->first();
            $chat = DB::table('chats')->where('id', $tenant['chat_id'])->first();
            $turn = DB::table('execution_turn_journal')->where('turn_id', $tenant['turn_id'])->first();
            $workspaceState = DB::table('wiki_workspace_state')->where('workspace_id', $tenant['workspace_id'])->first();
            $operation = DB::table('wiki_operations')->where('id', $tenant['wiki_operation_id'])->first();
            $usageScope = DB::table('ai_usage_scopes')
                ->where('origin_type', 'wiki_operation')
                ->where('origin_id', $tenant['wiki_operation_id'])
                ->first();
            $wallet = DB::table('billing_wallets')->where('company_id', $tenant['company_id'])->first();
            $topup = DB::table('billing_topups')->where('company_id', $tenant['company_id'])->first();
            $transaction = DB::table('billing_transactions')
                ->where('company_id', $tenant['company_id'])
                ->where('billing_topup_id', $topup->id)
                ->first();

            expect($company)->not->toBeNull()
                ->and($company->created_by_user_id)->toBeNull()
                ->and($project->company_id)->toBe($tenant['company_id'])
                ->and($apiKey->project_id)->toBe($tenant['project_id'])
                ->and($apiKey->created_by_user_id)->toBeNull()
                ->and($workspace->project_id)->toBe($tenant['project_id'])
                ->and($workspace->created_by_user_id)->toBeNull()
                ->and($team->project_id)->toBe($tenant['project_id'])
                ->and($agent->project_id)->toBe($tenant['project_id'])
                ->and($agent->created_by_user_id)->toBeNull()
                ->and($team->created_by_user_id)->toBeNull()
                ->and($chat->project_id)->toBe($tenant['project_id'])
                ->and($chat->workspace_id)->toBe($tenant['workspace_id'])
                ->and($chat->team_id)->toBe($tenant['team_id'])
                ->and($chat->created_by_user_id)->toBeNull()
                ->and($turn->project_id)->toBe($tenant['project_id'])
                ->and($turn->api_key_id)->toBe($tenant['api_key_id'])
                ->and($turn->actor_user_id)->toBeNull()
                ->and($turn->chat_id)->toBe($tenant['chat_id'])
                ->and($turn->workspace_id)->toBe($tenant['workspace_id'])
                ->and($turn->team_id)->toBe($tenant['team_id'])
                ->and($turn->claim_token)->toBe($tenant['turn_claim_token'])
                ->and((int) $turn->fence)->toBe(2)
                ->and($workspaceState)->not->toBeNull()
                ->and($operation->project_id)->toBe($tenant['project_id'])
                ->and($operation->api_key_id)->toBe($tenant['api_key_id'])
                ->and($operation->actor_user_id)->toBeNull()
                ->and($operation->workspace_id)->toBe($tenant['workspace_id'])
                ->and($operation->status)->toBe('running')
                ->and($operation->claim_token)->toBe($tenant['wiki_claim_token'])
                ->and((int) $operation->fence)->toBe(3)
                ->and($operation->phase)->toBe('inbox')
                ->and($usageScope->project_id)->toBe($tenant['project_id'])
                ->and($usageScope->api_key_id)->toBe($tenant['api_key_id'])
                ->and($usageScope->actor_user_id)->toBeNull()
                ->and($usageScope->workspace_id)->toBe($tenant['workspace_id'])
                ->and($usageScope->chat_id)->toBeNull()
                ->and($wallet->company_id)->toBe($tenant['company_id'])
                ->and($wallet->currency)->toBe('EUR')
                ->and($wallet->balance_amount)->toBe('100.000000000000')
                ->and($wallet->reserved_amount)->toBe('0.000000000000')
                ->and($topup->company_id)->toBe($tenant['company_id'])
                ->and($topup->credit_amount)->toBe('100.000000000000')
                ->and($topup->fee_amount)->toBe('5.500000000000')
                ->and($topup->subtotal_amount)->toBe('105.500000000000')
                ->and($topup->status)->toBe('paid')
                ->and($topup->created_by_user_id)->toBeNull()
                ->and($topup->stripe_livemode)->toBeFalse()
                ->and($transaction->company_id)->toBe($tenant['company_id'])
                ->and($transaction->wallet_id)->toBe($wallet->id)
                ->and($transaction->project_id)->toBeNull()
                ->and($transaction->api_key_id)->toBeNull()
                ->and($transaction->kind)->toBe('topup_credit')
                ->and($transaction->amount)->toBe('100.000000000000')
                ->and($transaction->source_kind)->toBe('billing_topup')
                ->and($transaction->source_id)->toBe($topup->id);
        }

        foreach ($tenantIdentities as $identities) {
            expect(array_unique($identities))->toHaveCount(9);
        }

        expect(array_unique($turnClaims))->toHaveCount(9)
            ->and(array_unique($wikiClaims))->toHaveCount(9);

        foreach ($tables as $table) {
            $expectedAdded = match ($table) {
                'users' => 0,
                'models' => 4,
                default => 9,
            };

            expect(DB::table($table)->count())->toBe($countsBefore[$table] + $expectedAdded, $table);
        }

        expect(DB::table('users')->orderBy('id')->pluck('id')->all())->toBe($userIdsBefore);

        $medianCache = Cache::store('database')->get(app(ModelCostMedianService::class)->cacheKey());
        expect($medianCache['medians'][$models['median']])->toBe('0.010000000000')
            ->and($medianCache['medians'][$models['priced']])->toBe('0.001000000000')
            ->and($medianCache['medians'][$models['unknown']])->toBe('0.010000000000')
            ->and($medianCache['medians'])->not->toHaveKey($models['fallback']);

        Http::assertNothingSent();
        Queue::assertNothingPushed();
    } finally {
        app()->forgetScopedInstances();
        config($configSnapshot);
        env101BillingSeederRestore($environmentSnapshot);
        env101BillingSeederCleanup($values);
    }

    expect(env101BillingSeederSnapshot($names))->toBe($environmentSnapshot)
        ->and(env101BillingSeederConfigSnapshot())->toBe($configSnapshot)
        ->and(app(ProjectContext::class)->isResolved())->toBeFalse()
        ->and(file_exists($statePath))->toBeFalse()
        ->and(is_dir(dirname(dirname(dirname($statePath)))))->toBeFalse();
})->with(['pgsql', '127.0.0.1']);
