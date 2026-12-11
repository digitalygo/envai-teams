<?php

declare(strict_types=1);

use App\Models\User;
use Illuminate\Support\Facades\Hash;

describe('Me Auth endpoint', function (): void {
    it('returns only the sanitized human identity, verification, and global flag', function (): void {
        $user = User::factory()->unverified()->create([
            'name' => 'Human Person',
            'email' => 'human@example.com',
            'password' => Hash::make('secret-password'),
            'remember_token' => 'secret-remember-token',
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/auth/me');

        $response->assertOk()
            ->assertJsonPath('data.id', $user->getKey())
            ->assertJsonPath('data.name', 'Human Person')
            ->assertJsonPath('data.email', 'human@example.com')
            ->assertJsonPath('data.email_verified', false)
            ->assertJsonPath('data.email_verified_at', null)
            ->assertJsonPath('data.is_super_admin', false)
            ->assertJsonMissingPath('data.password')
            ->assertJsonMissingPath('data.remember_token')
            ->assertJsonMissingPath('data.companies')
            ->assertJsonMissingPath('data.projects');

        expect($response->getContent())->not->toContain((string) $user->password)
            ->and($response->getContent())->not->toContain('secret-remember-token');
    });

    it('reports the verified state and super admin flag without secrets', function (): void {
        $user = User::factory()->superAdmin()->create();

        $this->actingAs($user)->getJson('/api/v1/auth/me')
            ->assertOk()
            ->assertJsonPath('data.email_verified', true)
            ->assertJsonPath('data.is_super_admin', true)
            ->assertJsonPath('data.email_verified_at', $user->email_verified_at->toISOString());
    });

    it('rejects unauthenticated requests and bearer credentials without session fallback', function (): void {
        $user = User::factory()->create();

        $this->getJson('/api/v1/auth/me')->assertUnauthorized();

        $this->actingAs($user)->withToken('envai_sk_invalid')->getJson('/api/v1/auth/me')
            ->assertUnauthorized()
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
