<?php

declare(strict_types=1);

use App\Models\User;
use Illuminate\Support\Facades\Route;

describe('Retired admin panel', function (): void {
    it('does not register the legacy routes or load Filament', function (): void {
        expect(Route::has('filament.admin.auth.login'))->toBeFalse()
            ->and(Route::has('filament.admin.home'))->toBeFalse()
            ->and(class_exists('Filament\\Panel'))->toBeFalse();
    });

    it('does not expose the admin panel to guests', function (string $path): void {
        $this->get($path)->assertNotFound();
    })->with(['/admin', '/admin/login', '/admin/register', '/admin/api-keys']);

    it('does not expose the admin panel to signed-in users', function (bool $superAdmin): void {
        $user = $superAdmin ? User::factory()->superAdmin()->create() : User::factory()->create();

        $this->actingAs($user)->get('/admin')->assertNotFound();
        $this->actingAs($user)->get('/admin/login')->assertNotFound();
    })->with([true, false]);
});
