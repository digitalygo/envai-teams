<?php

use Illuminate\Support\Facades\Route;

Route::get('/', function () {
    return [];
});

Route::group(['prefix' => 'v1'], function () {
    Route::get('/up', \App\Actions\v1\System\UpSystemAction::class);
});
