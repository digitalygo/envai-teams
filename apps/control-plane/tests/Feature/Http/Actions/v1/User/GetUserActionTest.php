<?php

declare(strict_types=1);

use App\Actions\v1\User\GetUserAction;
use App\Models\User;
use Illuminate\Support\Facades\Event;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Get User endpoint', function (): void {
    it('rejects a non-super-admin at the action boundary', function (): void {
        expect(fn () => app(GetUserAction::class)->handle(User::factory()->create(), 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV'))
            ->toThrow(AccessDeniedHttpException::class);
    });

    it('returns a global identity to a super admin', function (): void {
        $superAdmin = User::factory()->superAdmin()->create();
        $target = User::factory()->create(['name' => 'Target', 'email' => 'target@example.com']);

        $this->actingAs($superAdmin)
            ->getJson('/api/v1/users/'.$target->getKey())
            ->assertOk()
            ->assertJsonPath('data.id', $target->getKey())
            ->assertJsonPath('data.email', 'target@example.com')
            ->assertJsonMissingPath('data.password')
            ->assertJsonMissingPath('data.remember_token');
    });

    it('returns 404 to a super admin for an unknown identity', function (): void {
        $this->actingAs(User::factory()->superAdmin()->create())
            ->getJson('/api/v1/users/usr_01ARZ3NDEKTSV4RRFFQ69G5FAV')
            ->assertNotFound();
    });

    it('forbids a company admin for both existing and unknown identities', function (): void {
        $companyAdmin = $this->companyAdmin($this->createCompany('Company'));
        $target = User::factory()->create();
        $retrievedUserIds = [];

        Event::listen('eloquent.retrieved: '.User::class, static function (User $user) use (&$retrievedUserIds): void {
            $retrievedUserIds[] = $user->getKey();
        });

        $this->actingAs($companyAdmin)
            ->getJson('/api/v1/users/'.$target->getKey())
            ->assertForbidden();
        $this->actingAs($companyAdmin)
            ->getJson('/api/v1/users/usr_01ARZ3NDEKTSV4RRFFQ69G5FAV')
            ->assertForbidden();

        expect($retrievedUserIds)->not->toContain($target->getKey());
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $unverified = User::factory()->unverified()->create();
        $target = User::factory()->create();

        $this->getJson('/api/v1/users/'.$target->getKey())->assertUnauthorized();
        $this->actingAs($unverified)->getJson('/api/v1/users/'.$target->getKey())
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)->withToken('envai_sk_invalid')
            ->getJson('/api/v1/users/'.$target->getKey())
            ->assertUnauthorized();
    });
});
