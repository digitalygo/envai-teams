<?php

declare(strict_types=1);

use App\Providers\AppServiceProvider;
use Illuminate\Support\Facades\URL;

it('forces https url generation when the environment is production', function (): void {
    $previousEnvironment = app()['env'];
    URL::forceScheme(null);

    try {
        app()['env'] = 'production';

        (new AppServiceProvider(app()))->boot();

        expect(URL::to('/foo'))->toBe('https://localhost/foo');
    } finally {
        app()['env'] = $previousEnvironment;
        URL::forceScheme(null);
    }
});

it('keeps http url generation when the environment is not production', function (): void {
    $previousEnvironment = app()['env'];
    URL::forceScheme(null);

    try {
        app()['env'] = 'local';

        (new AppServiceProvider(app()))->boot();

        expect(URL::to('/foo'))->toBe('http://localhost/foo');
    } finally {
        app()['env'] = $previousEnvironment;
        URL::forceScheme(null);
    }
});
