<?php

use App\Providers\AiServiceProvider;
use App\Providers\AppServiceProvider;
use App\Providers\BillingPaymentsServiceProvider;
use App\Providers\Filament\AdminPanelProvider;
use App\Providers\MediaServiceProvider;

return [
    AppServiceProvider::class,
    BillingPaymentsServiceProvider::class,
    AiServiceProvider::class,
    AdminPanelProvider::class,
    MediaServiceProvider::class,
];
