<?php

declare(strict_types=1);

use App\Actions\v1\Billing\CheckAdmissionBillingAction;
use App\Actions\v1\Billing\ReleaseBillingAction;
use App\Actions\v1\Billing\ReserveBillingAction;
use App\Actions\v1\Billing\SettleBillingAction;
use Illuminate\Support\Facades\Route;

Route::post('admissions/check', CheckAdmissionBillingAction::class);
Route::post('reservations', ReserveBillingAction::class);
Route::post('reservations/{reservation}/settle', SettleBillingAction::class);
Route::post('reservations/{reservation}/release', ReleaseBillingAction::class);
