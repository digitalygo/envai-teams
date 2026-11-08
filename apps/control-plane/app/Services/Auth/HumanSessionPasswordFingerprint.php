<?php

declare(strict_types=1);

namespace App\Services\Auth;

use App\Models\User;
use Illuminate\Support\Facades\Auth;

final class HumanSessionPasswordFingerprint
{
    public function capture(User $user, string $guardName): void
    {
        $request = request();

        if (! $request->hasSession()) {
            return;
        }

        $guard = Auth::guard($guardName);
        $passwordHash = $user->getAuthPassword();

        if (method_exists($guard, 'hashPasswordForCookie')) {
            $passwordHash = $guard->hashPasswordForCookie($passwordHash);
        }

        $request->session()->put('password_hash_'.$guardName, $passwordHash);
    }
}
