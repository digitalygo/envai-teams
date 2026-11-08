<?php

declare(strict_types=1);

use App\Actions\v1\User\IndexUserAction;
use App\Models\User;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Index User endpoint', function (): void {
    it('rejects a non-super-admin at the action boundary', function (): void {
        expect(fn () => app(IndexUserAction::class)->handle(User::factory()->create(), 25))
            ->toThrow(AccessDeniedHttpException::class);
    });

    it('lists global identities for a super admin without secrets', function (): void {
        $superAdmin = User::factory()->superAdmin()->create();
        $first = User::factory()->create(['name' => 'First Person', 'email' => 'first@example.com']);
        $second = User::factory()->create(['name' => 'Second Person', 'email' => 'second@example.com']);

        $response = $this->actingAs($superAdmin)->getJson('/api/v1/users?per_page=10');

        $response->assertOk()
            ->assertJsonCount(3, 'data')
            ->assertJsonPath('meta.total', 3);

        $users = collect($response->json('data'))->keyBy('id');

        expect($users[$first->getKey()]['email'])->toBe('first@example.com')
            ->and($users[$second->getKey()]['name'])->toBe('Second Person')
            ->and($response->getContent())->not->toContain('password')
            ->and($response->getContent())->not->toContain('remember_token');
    });

    it('forbids every non-super-admin, including a company admin', function (): void {
        $company = $this->createCompany('Company');
        $companyAdmin = $this->companyAdmin($company);
        User::factory()->create();

        $this->actingAs($companyAdmin)
            ->getJson('/api/v1/users')
            ->assertForbidden()
            ->assertJsonPath('error.type', 'access_denied');
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $unverified = User::factory()->unverified()->create();

        $this->getJson('/api/v1/users')->assertUnauthorized();
        $this->actingAs($unverified)->getJson('/api/v1/users')
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)->withToken('envai_sk_invalid')->getJson('/api/v1/users')->assertUnauthorized();
    });
});
