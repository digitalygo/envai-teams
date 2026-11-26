<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\ImageGenerationRequestRecord;
use App\Models\User;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Bus;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Tests\Support\InteractsWithHumanSession;
use Tests\Support\InteractsWithMediaTenancy;

uses(RefreshDatabase::class, InteractsWithMediaTenancy::class, InteractsWithHumanSession::class);

describe('POST /api/v1/images/generations session handling', function (): void {
    it('returns 202 without Set-Cookie or session persistence for a valid project key', function (): void {
        config(['session.driver' => 'database']);
        config()->set('services.recraft.api_key', 'test-recraft-key');
        config()->set('services.recraft.base_url', 'https://external.api.recraft.ai');

        Http::fake();
        Bus::fake();

        $this->prepareMediaProject();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1',
            'providers' => ['recraft'],
            'prompt' => 'A clean minimal mountain silhouette',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonPath('data.model', 'recraft-ai/recraft-v4.1')
            ->assertJsonPath('data.provider', 'recraft');

        expect($response->headers->has('Set-Cookie'))->toBeFalse()
            ->and($response->headers->getCookies())->toBe([])
            ->and(DB::table('sessions')->count())->toBe(0)
            ->and(ImageGenerationRequestRecord::query()->count())->toBe(1);
    });

    it('returns 401 without Set-Cookie or session persistence for invalid or malformed bearer headers', function (string $authorizationHeader): void {
        config(['session.driver' => 'database']);

        $response = $this->withHeader('Authorization', $authorizationHeader)
            ->postJson('/api/v1/images/generations', [
                'model' => 'recraft-ai/recraft-v4.1',
                'providers' => ['recraft'],
                'prompt' => 'A clean minimal mountain silhouette',
                'webhook_url' => 'https://example.com/webhook',
            ]);

        $response
            ->assertUnauthorized()
            ->assertJsonPath('error.type', 'unauthenticated');

        expect($response->headers->has('Set-Cookie'))->toBeFalse()
            ->and($response->headers->getCookies())->toBe([])
            ->and(DB::table('sessions')->count())->toBe(0);
    })->with([
        'invalid bearer token' => ['Bearer envai_sk_invalid_token'],
        'malformed authorization scheme' => ['Basic dGVzdDp0ZXN0'],
    ]);

    it('returns 401 without Set-Cookie when an invalid bearer is sent alongside a valid human session', function (): void {
        $this->useDatabaseSessionsWithCsrf();
        $user = User::factory()->create([
            'password' => 'secret-password',
            'email_verified_at' => now(),
        ]);
        $project = $this->projectFor($user);

        $this->bootstrapHumanSession();
        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'secret-password',
        ])->assertOk();

        $sessionsBefore = DB::table('sessions')->count();

        $response = $this->withHeader('X-Envai-Project-Id', (string) $project->getKey())
            ->withHeader('Authorization', 'Bearer envai_sk_invalid_token')
            ->postJson('/api/v1/images/generations', [
                'model' => 'recraft-ai/recraft-v4.1',
                'providers' => ['recraft'],
                'prompt' => 'A clean minimal mountain silhouette',
                'webhook_url' => 'https://example.com/webhook',
            ]);

        $response
            ->assertUnauthorized()
            ->assertJsonPath('error.type', 'unauthenticated');

        expect($response->headers->has('Set-Cookie'))->toBeFalse()
            ->and($response->headers->getCookies())->toBe([])
            ->and(DB::table('sessions')->count())->toBe($sessionsBefore);
    });

    it('preserves 419 without CSRF and 403 paid denial for a real human session without Authorization', function (): void {
        $this->useDatabaseSessionsWithCsrf();
        $user = User::factory()->create([
            'password' => 'secret-password',
            'email_verified_at' => now(),
        ]);
        $company = $this->createCompany();
        $this->addCompanyMember($company, $user, CompanyRole::Admin);
        $project = $this->createProject($company);

        $this->bootstrapHumanSession();
        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'secret-password',
        ])->assertOk();

        $this->withHeader('X-Envai-Project-Id', (string) $project->getKey());

        $this->postWithHumanCsrfToken('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1',
            'providers' => ['recraft'],
            'prompt' => 'A clean minimal mountain silhouette',
            'webhook_url' => 'https://example.com/webhook',
        ], null)
            ->assertStatus(419)
            ->assertJsonPath('error.type', 'csrf_token_mismatch');

        $this->postWithHumanCsrf('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1',
            'providers' => ['recraft'],
            'prompt' => 'A clean minimal mountain silhouette',
            'webhook_url' => 'https://example.com/webhook',
        ])
            ->assertForbidden();
    });

    it('preserves 422 validation errors without Set-Cookie or session persistence for a valid project key', function (): void {
        config(['session.driver' => 'database']);

        $this->prepareMediaProject();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1',
            'prompt' => 'Missing webhook url',
        ]);

        $response
            ->assertUnprocessable()
            ->assertJsonPath('error.type', 'validation_error');

        expect($response->headers->has('Set-Cookie'))->toBeFalse()
            ->and($response->headers->getCookies())->toBe([])
            ->and(DB::table('sessions')->count())->toBe(0);
    });
});
