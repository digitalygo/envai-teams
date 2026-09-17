<?php

use App\Providers\AiServiceProvider;
use App\Providers\AppServiceProvider;
use App\Providers\Filament\AdminPanelProvider;
use App\Providers\MediaServiceProvider;

return [
    AppServiceProvider::class,
    AiServiceProvider::class,
    AdminPanelProvider::class,
    MediaServiceProvider::class,
];
