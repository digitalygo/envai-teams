<?php

declare(strict_types=1);

use App\Actions\v1\System\JwksSystemAction;
use Illuminate\Support\Facades\Route;

Route::get('/', function () {
    return view('welcome');
});

Route::get('/.well-known/jwks.json', JwksSystemAction::class);
