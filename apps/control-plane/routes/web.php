<?php

declare(strict_types=1);

use App\Actions\v1\System\JwksSystemAction;
use App\Services\Wiki\WebhookSigner;
use Illuminate\Support\Facades\Route;

Route::get('/', function () {
    return view('welcome');
});

Route::get('/.well-known/jwks.json', JwksSystemAction::class);

Route::get('/.well-known/wiki-webhook-jwks.json', fn () => response()->json(app(WebhookSigner::class)->jwks()));
