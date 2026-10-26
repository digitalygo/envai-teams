<?php

declare(strict_types=1);

use App\Auth\ApiKeyGuard;
use App\Models\ApiKey;
use App\Models\User;
use Illuminate\Support\Facades\Artisan;

function devApiKeyTokenFromOutput(string $output): string
{
    preg_match('/envai_sk_[A-Za-z0-9.\-_]+/', $output, $matches);

    return $matches[0];
}

beforeEach(function (): void {
    app()->detectEnvironment(fn () => 'testing');
});

afterEach(function (): void {
    app()->detectEnvironment(fn () => 'testing');
});

describe('DevApiKey command', function (): void {
    it('refuses to run outside the local or testing environment', function (): void {
        app()->detectEnvironment(fn () => 'production');

        $this->artisan('dev:api-key')
            ->expectsOutput('This command can only run in the local or testing environment.')
            ->assertExitCode(1);

        expect(User::query()->count())->toBe(0);
        expect(ApiKey::query()->count())->toBe(0);
    });

    it('creates a dev user and an api key with a printed token', function (): void {
        $exitCode = Artisan::call('dev:api-key');

        expect($exitCode)->toBe(0);
        expect(User::query()->count())->toBe(1);
        expect(ApiKey::query()->count())->toBe(1);

        $user = User::query()->firstOrFail();
        $apiKey = ApiKey::query()->firstOrFail();

        expect($user->email)->toMatch('/^dev\+[a-z0-9]{26}@example\.com$/');
        expect($user->name)->toBe('Dev test user');
        expect($apiKey->created_by_user_id)->toBe($user->getKey());
        expect($apiKey->project_id)->not->toBeNull();
        expect($apiKey->name)->toBe('dev test key');

        $output = Artisan::output();
        expect($output)->toContain($user->getKey());
        expect($output)->toContain($user->email);
        expect($output)->toContain('password');
        expect($output)->toContain($apiKey->id);
        expect($output)->toContain('curl -H "Authorization: Bearer ');
        expect(preg_match_all('/envai_sk_/', $output))->toBe(1);
    });

    it('prints a token that authenticates through the guard', function (): void {
        Artisan::call('dev:api-key');

        $token = devApiKeyTokenFromOutput(Artisan::output());
        $apiKey = ApiKey::query()->firstOrFail();

        expect($token)->toStartWith('envai_sk_');
        $resolved = app(ApiKeyGuard::class)->verify($token);

        expect($resolved)->not->toBeNull();
        expect($resolved->projectId())->toBe($apiKey->project_id);
    });

    it('honours the never expiry with no exp claim', function (): void {
        $exitCode = Artisan::call('dev:api-key', ['--expires-in' => 'never']);

        expect($exitCode)->toBe(0);

        $apiKey = ApiKey::query()->firstOrFail();
        expect($apiKey->expires_at)->toBeNull();

        $token = devApiKeyTokenFromOutput(Artisan::output());
        $payload = json_decode((string) base64_decode(strtr(explode('.', substr($token, 35))[1], '-_', '+/'), true), true);
        expect($payload)->not->toHaveKey('exp');
    });

    it('defaults to an expiry about 30 days ahead with an exp claim', function (): void {
        $before = now();

        $exitCode = Artisan::call('dev:api-key');

        expect($exitCode)->toBe(0);

        $apiKey = ApiKey::query()->firstOrFail();
        $expected = $before->timestamp + 30 * 86400;
        expect($apiKey->expires_at->timestamp)->toBeGreaterThanOrEqual($expected - 5);
        expect($apiKey->expires_at->timestamp)->toBeLessThanOrEqual($expected + 5);

        $token = devApiKeyTokenFromOutput(Artisan::output());
        $payload = json_decode((string) base64_decode(strtr(explode('.', substr($token, 35))[1], '-_', '+/'), true), true);
        expect($payload['exp'])->toBe($apiKey->expires_at->timestamp);
    });

    it('creates a different user and key on consecutive runs', function (): void {
        Artisan::call('dev:api-key');
        $firstUser = User::query()->orderBy('id')->firstOrFail();
        $firstKey = ApiKey::query()->orderBy('id')->firstOrFail();

        Artisan::call('dev:api-key');
        $secondUser = User::query()->orderByDesc('id')->firstOrFail();
        $secondKey = ApiKey::query()->orderByDesc('id')->firstOrFail();

        expect(User::query()->count())->toBe(2);
        expect(ApiKey::query()->count())->toBe(2);
        expect($secondUser->getKey())->not->toBe($firstUser->getKey());
        expect($secondUser->email)->not->toBe($firstUser->email);
        expect($secondKey->getKey())->not->toBe($firstKey->getKey());
    });

    it('issues a key for an existing user by email without creating a new user', function (): void {
        $existing = User::factory()->create([
            'name' => 'Existing user',
            'email' => 'existing@example.com',
        ]);
        $usersBefore = User::query()->count();

        $exitCode = Artisan::call('dev:api-key', [
            '--email' => 'Existing@Example.COM',
            '--name' => 'existing key',
        ]);

        expect($exitCode)->toBe(0);
        expect(User::query()->count())->toBe($usersBefore);
        expect(ApiKey::query()->count())->toBe(1);

        $apiKey = ApiKey::query()->firstOrFail();
        expect($apiKey->created_by_user_id)->toBe($existing->getKey());
        expect($apiKey->project_id)->not->toBeNull();
        expect($apiKey->name)->toBe('existing key');

        $output = Artisan::output();
        expect($output)->toContain($existing->getKey());
        expect($output)->toContain($existing->email);
        expect($output)->not->toContain('password');
        expect($output)->toContain($apiKey->id);
        expect($output)->toContain('curl -H "Authorization: Bearer ');
    });

    it('fails with a clear error when the email does not match any user', function (): void {
        $usersBefore = User::query()->count();

        $this->artisan('dev:api-key', ['--email' => 'missing@example.com'])
            ->expectsOutput('No user found with email missing@example.com.')
            ->assertExitCode(1);

        expect(User::query()->count())->toBe($usersBefore);
        expect(ApiKey::query()->count())->toBe(0);
    });
});
