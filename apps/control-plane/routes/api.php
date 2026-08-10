<?php

use App\Actions\v1\Artifact\Download as ArtifactDownload;
use App\Actions\v1\Image\Generate as ImageGenerate;
use App\Actions\v1\Image\Get as ImageGet;
use App\Actions\v1\Image\Models as ImageModels;
use App\Actions\v1\Image\Upload as ImageUpload;
use App\Actions\v1\ProviderWebhook\Handle as ProviderWebhookHandle;
use App\Actions\v1\System\UpSystemAction;
use App\Actions\v1\Tests\Images\GenerateImageAction;
use Illuminate\Support\Facades\Route;

Route::get('/', function () {
    return [];
});

Route::group(['prefix' => 'v1'], function () {
    Route::get('/up', UpSystemAction::class);

    Route::group(['prefix' => 'tests'], function () {
        Route::post('/images/generate', GenerateImageAction::class)->middleware('throttle:10,1');
    });

    Route::group(['prefix' => 'images', 'middleware' => 'env.local_testing'], function () {
        Route::post('/generations', ImageGenerate::class);
        Route::get('/generations/{record}', ImageGet::class);
        Route::post('/uploads', ImageUpload::class);
        Route::get('/models', ImageModels::class);
    });

    Route::get('/artifacts/download', ArtifactDownload::class)
        ->name('artifacts.download')
        ->middleware('signed:relative');

    Route::group(['prefix' => 'webhooks/providers'], function () {
        Route::post('/{provider}', ProviderWebhookHandle::class);
    });
});
