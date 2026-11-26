<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\Project;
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

    it('grants panel access only to persisted super admins on the admin panel', function (): void {
        $superAdmin = User::factory()->superAdmin()->create();
        $regular = User::factory()->create();

        expect($superAdmin)->toBeInstanceOf(FilamentUser::class);
        expect($superAdmin->canAccessPanel(Filament::getPanel('admin')))->toBeTrue();
        expect($regular->canAccessPanel(Filament::getPanel('admin')))->toBeFalse();
        expect($superAdmin->canAccessPanel(Panel::make()->id('other')))->toBeFalse();
        expect((new User)->canAccessPanel(Filament::getPanel('admin')))->toBeFalse();
    });

    it('redirects guests to the panel login page', function (): void {
        $this->get('/admin')->assertRedirect('/admin/login');
    });

    it('denies the panel root to a regular user and exposes no dashboard page', function (): void {
        $user = User::factory()->create();

        $this->actingAs($user)->get('/admin')->assertForbidden();

        expect(Route::has('filament.admin.pages.dashboard'))->toBeFalse();
    });

    it('redirects a super admin away from the panel root after the api keys surface is retired', function (): void {
        $superAdmin = User::factory()->superAdmin()->create();

        $this->actingAs($superAdmin)->get('/admin')->assertRedirect('/');
        $this->actingAs($superAdmin)->get('/admin/api-keys')->assertNotFound();
    });

    it('denies the retired api keys surface to a regular user', function (): void {
        $user = User::factory()->create();

        $this->actingAs($user)->get('/admin/api-keys')->assertNotFound();
    });

    it('denies panel access to a bearer api key without a web session', function (): void {
        $user = User::factory()->create();
        $project = Project::factory()->create();
        [, $token] = app(ApiKeyService::class)->createForProject($project, $user, 'CI token');

        $this->withToken($token)->get('/admin')->assertRedirect('/admin/login');
    });

    it('does not expose a registration route', function (): void {
        expect(Route::has('filament.admin.auth.register'))->toBeFalse();
        $this->get('/admin/register')->assertNotFound();
    });

    it('logs a super admin in without restoring the api keys surface', function (): void {
        $user = User::factory()->superAdmin()->create();

        Livewire::test(Login::class)
            ->fillForm(['email' => $user->email, 'password' => 'password'])
            ->call('authenticate')
            ->assertRedirect('/admin');

        $this->actingAs($user)->get('/admin')->assertRedirect('/');
        $this->actingAs($user)->get('/admin/api-keys')->assertNotFound();
        expect(ApiKey::query()->count())->toBe(0);
    });
});
