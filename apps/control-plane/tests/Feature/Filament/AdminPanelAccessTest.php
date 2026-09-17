<?php

declare(strict_types=1);

use App\Models\User;
use App\Services\Auth\ApiKeyService;
use Filament\Auth\Pages\Login;
use Filament\Facades\Filament;
use Filament\Models\Contracts\FilamentUser;
use Filament\Panel;
use Illuminate\Support\Facades\Route;
use Livewire\Livewire;

describe('Admin panel access', function (): void {
    it('configures the admin panel on the web guard', function (): void {
        $panel = Filament::getPanel('admin');

        expect($panel->getId())->toBe('admin');
        expect($panel->getPath())->toBe('admin');
        expect($panel->getAuthGuard())->toBe('web');
        expect($panel->getBrandName())->toBe('EnvAI AaaS');
    });

    it('grants panel access only for the admin panel id and only to persisted users', function (): void {
        $user = User::factory()->create();

        expect($user)->toBeInstanceOf(FilamentUser::class);
        expect($user->canAccessPanel(Filament::getPanel('admin')))->toBeTrue();
        expect($user->canAccessPanel(Panel::make()->id('other')))->toBeFalse();
        expect((new User)->canAccessPanel(Filament::getPanel('admin')))->toBeFalse();
    });

    it('redirects guests to the panel login page', function (): void {
        $this->get('/admin')->assertRedirect('/admin/login');
    });

    it('redirects the panel root to the api keys surface and registers no dashboard page', function (): void {
        $user = User::factory()->create();

        $this->actingAs($user)->get('/admin')->assertRedirect('/admin/api-keys');

        expect(Route::has('filament.admin.pages.dashboard'))->toBeFalse();
    });

    it('lets an authenticated web user reach the api keys surface from the panel root', function (): void {
        $user = User::factory()->create();

        $this->actingAs($user)->get('/admin')->assertRedirect('/admin/api-keys');
        $this->actingAs($user)->get('/admin/api-keys')->assertOk();
    });

    it('denies panel access to a bearer api key without a web session', function (): void {
        $user = User::factory()->create();
        [, $token] = app(ApiKeyService::class)->create($user, 'CI token');

        $this->withToken($token)->get('/admin')->assertRedirect('/admin/login');
    });

    it('does not expose a registration route', function (): void {
        expect(Route::has('filament.admin.auth.register'))->toBeFalse();
        $this->get('/admin/register')->assertNotFound();
    });

    it('lands an authenticated user on the api keys surface after login', function (): void {
        $user = User::factory()->create();

        Livewire::test(Login::class)
            ->fillForm(['email' => $user->email, 'password' => 'password'])
            ->call('authenticate')
            ->assertRedirect('/admin');

        $this->actingAs($user)->get('/admin')->assertRedirect('/admin/api-keys');
    });
});
