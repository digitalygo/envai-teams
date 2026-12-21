<?php

declare(strict_types=1);

use App\Services\ModelCatalog\Exceptions\ModelCatalogSyncException;
use App\Services\ModelCatalog\OpenRouterModelCatalogClient;
use Carbon\CarbonImmutable;
use Carbon\CarbonInterval;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Sleep;

function openRouterCatalogClient(array $settings = []): OpenRouterModelCatalogClient
{
    return new OpenRouterModelCatalogClient(
        apiKey: array_key_exists('apiKey', $settings) ? $settings['apiKey'] : 'test-key',
        baseUrl: $settings['baseUrl'] ?? 'https://openrouter.ai/api/v1',
        connectTimeoutSeconds: $settings['connectTimeoutSeconds'] ?? 5,
        timeoutSeconds: $settings['timeoutSeconds'] ?? 10,
        maxAttempts: $settings['maxAttempts'] ?? 3,
        retryDelayMilliseconds: $settings['retryDelayMilliseconds'] ?? 0,
        maxRetryAfterSeconds: $settings['maxRetryAfterSeconds'] ?? 30,
        pageSize: $settings['pageSize'] ?? 500,
        maxPages: $settings['maxPages'] ?? 20,
    );
}

function openRouterCatalogPage(array $modelIds, ?int $totalCount = null, ?string $next = null): array
{
    return [
        'data' => array_map(
            fn (string $id): array => ['id' => $id, 'name' => $id, 'created' => 1_700_000_000, 'architecture' => ['output_modalities' => ['text']]],
            $modelIds,
        ),
        'total_count' => $totalCount ?? count($modelIds),
        'links' => ['next' => $next],
    ];
}

beforeEach(function (): void {
    Http::preventStrayRequests();
});

afterEach(function (): void {
    Sleep::fake(false);
});

describe('OpenRouter model catalog client', function (): void {
    it('fetches the account scoped catalog with bearer auth and bounded paging', function (): void {
        Http::fake([
            'https://openrouter.ai/api/v1/models/user*' => Http::response(
                openRouterCatalogPage(['openai/gpt-5-mini']),
            ),
        ]);

        $fetch = openRouterCatalogClient()->fetch();

        expect($fetch->entries)->toHaveCount(1);
        expect($fetch->capturedAt)->toBeInstanceOf(CarbonImmutable::class);

        Http::assertSent(function (Request $request): bool {
            return str_starts_with($request->url(), 'https://openrouter.ai/api/v1/models/user')
                && str_contains($request->url(), 'limit=500')
                && str_contains($request->url(), 'offset=0')
                && str_contains($request->url(), 'output_modalities=all')
                && $request->hasHeader('Authorization', 'Bearer test-key')
                && $request->hasHeader('HTTP-Referer', 'https://envai.it')
                && $request->hasHeader('X-OpenRouter-Title', 'envai');
        });
    });

    it('attributes the model endpoints request to Envai', function (): void {
        Http::fake([
            'https://openrouter.ai/api/v1/models/vendor/model/endpoints' => Http::response([
                'data' => ['id' => 'vendor/model', 'endpoints' => [['name' => 'test endpoint']]],
            ]),
        ]);

        expect(openRouterCatalogClient()->fetchEndpoints('vendor/model'))->toBe([['name' => 'test endpoint']]);

        Http::assertSent(fn (Request $request): bool => $request->url() === 'https://openrouter.ai/api/v1/models/vendor/model/endpoints'
            && $request->hasHeader('HTTP-Referer', 'https://envai.it')
            && $request->hasHeader('X-OpenRouter-Title', 'envai'));
    });

    it('follows the next link across pages and accounts for the total count', function (): void {
        Http::fakeSequence()
            ->push(openRouterCatalogPage(['vendor/first'], 2, '/api/v1/models?offset=1&limit=1'))
            ->push(openRouterCatalogPage(['vendor/second'], 2));

        $fetch = openRouterCatalogClient(['pageSize' => 1])->fetch();

        expect($fetch->entries)->toHaveCount(2);
        Http::assertSentCount(2);

        Http::assertSent(fn (Request $request): bool => str_contains($request->url(), 'offset=1')
            && str_contains($request->url(), 'output_modalities=all'));
        Http::assertSent(fn (Request $request): bool => str_contains($request->url(), 'offset=0')
            && str_contains($request->url(), 'output_modalities=all'));
    });

    it('returns an empty catalog when the account has no models', function (): void {
        Http::fake([
            '*' => Http::response(openRouterCatalogPage([], 0)),
        ]);

        expect(openRouterCatalogClient()->fetch()->entries)->toBe([]);
    });

    it('fails when the api key is missing without sending a request', function (): void {
        Http::fake();

        expect(fn () => openRouterCatalogClient(['apiKey' => null])->fetch())
            ->toThrow(ModelCatalogSyncException::class, 'not configured');

        Http::assertNothingSent();
    });

    it('rejects redirects without following them', function (): void {
        Http::fake(['*' => Http::response('', 302, ['Location' => 'https://example.com/elsewhere'])]);

        expect(fn () => openRouterCatalogClient()->fetch())
            ->toThrow(ModelCatalogSyncException::class, 'status 302');

        Http::assertSentCount(1);
    });

    it('retries 429 and 500 responses up to the attempt budget', function (): void {
        Sleep::fake();

        Http::fakeSequence()
            ->push('', 429, ['Retry-After' => '2'])
            ->push('', 503)
            ->push(openRouterCatalogPage(['vendor/model']));

        $fetch = openRouterCatalogClient()->fetch();

        expect($fetch->entries)->toHaveCount(1);
        Http::assertSentCount(3);
        Sleep::assertSlept(fn (CarbonInterval $duration): bool => (int) $duration->totalMicroseconds === 2_000_000);
    });

    it('bounds the honored retry after delay', function (): void {
        Sleep::fake();

        Http::fakeSequence()
            ->push('', 429, ['Retry-After' => '99999'])
            ->push(openRouterCatalogPage(['vendor/model']));

        openRouterCatalogClient(['maxRetryAfterSeconds' => 30])->fetch();

        Sleep::assertSlept(fn (CarbonInterval $duration): bool => (int) $duration->totalMicroseconds === 30_000_000);
    });

    it('fails after the attempt budget on connection errors', function (): void {
        $attempts = 0;

        Http::fake(function () use (&$attempts): never {
            $attempts++;

            throw new ConnectionException('Connection refused');
        });

        expect(fn () => openRouterCatalogClient()->fetch())
            ->toThrow(ModelCatalogSyncException::class, 'connection error');

        expect($attempts)->toBe(3);
    });

    it('fails immediately on non retryable client errors without leaking the body', function (): void {
        Http::fake(['*' => Http::response(['error' => ['message' => 'Unauthorized secret body']], 401)]);

        try {
            openRouterCatalogClient()->fetch();
            $this->fail('Expected a ModelCatalogSyncException.');
        } catch (ModelCatalogSyncException $exception) {
            expect($exception->getMessage())->toBe('OpenRouter model catalog request failed with status 401.')
                ->and($exception->getMessage())->not->toContain('Unauthorized secret body');
        }

        Http::assertSentCount(1);
    });

    it('rejects incomplete pagination when the total count is not exhausted', function (): void {
        Http::fake(['*' => Http::response(openRouterCatalogPage(['vendor/model'], 2))]);

        expect(fn () => openRouterCatalogClient()->fetch())
            ->toThrow(ModelCatalogSyncException::class, 'pagination was incomplete');
    });

    it('rejects a next link that does not advance the offset', function (): void {
        Http::fake([
            '*' => Http::response(openRouterCatalogPage(['vendor/model'], 2, '/api/v1/models?offset=0')),
        ]);

        expect(fn () => openRouterCatalogClient()->fetch())
            ->toThrow(ModelCatalogSyncException::class, 'pagination was incomplete');
    });

    it('rejects a next link without an offset', function (): void {
        Http::fake([
            '*' => Http::response(openRouterCatalogPage(['vendor/model'], 2, '/api/v1/models?limit=1')),
        ]);

        expect(fn () => openRouterCatalogClient()->fetch())
            ->toThrow(ModelCatalogSyncException::class, 'malformed response');
    });

    it('stops at the configured page budget', function (): void {
        Http::fakeSequence()
            ->push(openRouterCatalogPage(['vendor/first'], 10, '/api/v1/models?offset=1'))
            ->push(openRouterCatalogPage(['vendor/second'], 10, '/api/v1/models?offset=2'));

        expect(fn () => openRouterCatalogClient(['maxPages' => 2])->fetch())
            ->toThrow(ModelCatalogSyncException::class, 'pagination was incomplete');
    });

    it('accepts a response without a links object', function (): void {
        Http::fake(['*' => Http::response([
            'data' => [['id' => 'vendor/model']],
            'total_count' => 1,
        ])]);

        expect(openRouterCatalogClient()->fetch()->entries)->toHaveCount(1);
    });

    it('rejects malformed envelopes', function (mixed $body): void {
        Http::fake(['*' => Http::response($body)]);

        expect(fn () => openRouterCatalogClient()->fetch())
            ->toThrow(ModelCatalogSyncException::class, 'malformed response');
    })->with([
        'missing data' => [['total_count' => 0]],
        'non list data' => [['data' => ['vendor/model' => []]]],
        'non array data' => [['data' => 'vendor/model']],
        'non integer total count' => [['data' => [], 'total_count' => 'many']],
        'non array links' => [['data' => [], 'links' => 'none']],
        'non string next link' => [['data' => [], 'links' => ['next' => 42]]],
        'empty next link' => [['data' => [], 'links' => ['next' => '']]],
        'non json body' => ['not-json'],
    ]);
});
