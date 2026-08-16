<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Models\User;
use App\Services\Auth\ApiKeyService;
use Illuminate\Console\Command;
use Illuminate\Support\Facades\App;
use Illuminate\Support\Str;

final class DevApiKey extends Command
{
    protected $signature = 'dev:api-key
                            {--expires-in=30d : Key expiry: 30d, 90d, 1y or never}
                            {--name=dev test key : Api key name}';

    protected $description = 'Create a local test user and api key. Local and testing environments only.';

    public function __construct(
        private readonly ApiKeyService $apiKeys,
    ) {
        parent::__construct();
    }

    public function handle(): int
    {
        if (! App::environment(['local', 'testing'])) {
            $this->error('This command can only run in the local or testing environment.');

            return self::FAILURE;
        }

        $user = User::factory()->create([
            'name' => 'Dev test user',
            'email' => 'dev+'.(string) Str::ulid().'@example.com',
        ]);
        [$apiKey, $token] = $this->apiKeys->create(
            $user,
            (string) $this->option('name'),
            null,
            (string) $this->option('expires-in'),
        );

        $this->table(['field', 'value'], [
            ['user id', $user->getKey()],
            ['email', $user->email],
            ['password', 'password'],
            ['api key id', $apiKey->id],
            ['key name', $apiKey->name],
            ['expires_at', $apiKey->expires_at?->toIso8601String() ?? 'never'],
        ]);

        $this->info('curl -H "Authorization: Bearer '.$token.'" http://localhost:8081/health');

        return self::SUCCESS;
    }
}
