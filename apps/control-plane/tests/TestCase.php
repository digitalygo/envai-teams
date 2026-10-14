<?php

declare(strict_types=1);

namespace Tests;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Helpers\DnsResolver;
use App\Services\Media\MediaClock;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Foundation\Testing\TestCase as BaseTestCase;
use Illuminate\Support\Facades\Http;
use Tests\Support\FakeDnsResolver;
use Tests\Support\HttpIsolation;

abstract class TestCase extends BaseTestCase
{
    use RefreshDatabase;

    protected function setUp(): void
    {
        parent::setUp();

        $this->app->instance(DnsResolver::class, new FakeDnsResolver);
        $httpIsolation = new HttpIsolation(Http::getFacadeRoot());
        $this->beforeApplicationDestroyed($httpIsolation->assertClean(...));

        ImageGenerationRequestRecord::creating(function (ImageGenerationRequestRecord $model): void {
            if ($model->expires_at === null) {
                $model->created_at ??= app(MediaClock::class)->now();
                $model->expires_at = $model->created_at->copy()->addHours(2);

                return;
            }

            if ($model->created_at === null) {
                $model->created_at = $model->expires_at->copy()->subHours(2);
            }
        });
    }
}
