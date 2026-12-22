<?php

declare(strict_types=1);

use App\Actions\v1\Image\Generate;
use App\Events\AI\ImageGenerationFinalized;
use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ApiKey;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\Project;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\InputImageType;
use App\Services\AI\Exceptions\ProviderConfigurationException;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Helpers\DtoRehydrationHelper;
use App\Services\AI\Helpers\ErrorNormalizer;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Providers\BlackForestLabs\BlackForestLabsProviderDriver;
use App\Services\AI\Providers\BlackForestLabs\Images\Flux2Flex;
use App\Services\AI\Providers\BlackForestLabs\Images\Flux2Klein4b;
use App\Services\AI\Providers\BlackForestLabs\Images\Flux2Klein9b;
use App\Services\AI\Providers\BlackForestLabs\Images\Flux2Max;
use App\Services\AI\Providers\BlackForestLabs\Images\Flux2Pro;
use App\Services\AI\Providers\BlackForestLabs\Images\FluxEraseV1;
use App\Services\AI\Providers\BlackForestLabs\Images\FluxOutpaintingV1;
use App\Services\AI\Providers\BlackForestLabs\Images\FluxPro10Fill;
use App\Services\AI\Providers\BlackForestLabs\Images\FluxVtoV1;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Factory;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;

beforeEach(function (): void {
    config()->set('services.black_forest_labs.api_key', 'test-bfl-key');
    config()->set('services.black_forest_labs.webhook_secret', 'test-bfl-secret');
    config()->set('services.black_forest_labs.base_url', 'https://api.bfl.ai');
    config()->set('app.url', 'https://envai.example.com');
});

function resolveBflDriver(): BlackForestLabsProviderDriver
{
    return new BlackForestLabsProviderDriver(app(Factory::class));
}

function bflProjectContext(): ProjectContext
{
    $project = Project::factory()->create();
    $apiKey = ApiKey::factory()->for($project)->create();

    return ProjectContext::forJob(
        (string) $project->getKey(),
        (string) $apiKey->getKey(),
        null,
    );
}

describe('BlackForestLabsProviderDriver registration', function (): void {
    it('registers provider key as black-forest-labs', function (): void {
        $driver = resolveBflDriver();

        expect($driver->key())->toBe('black-forest-labs');
    });

    it('registers nine model drivers', function (): void {
        $driver = resolveBflDriver();
        $models = $driver->models();

        expect($models)->toHaveKeys([
            'black-forest-labs/flux/flux-2-max',
            'black-forest-labs/flux/flux-2-pro',
            'black-forest-labs/flux/flux-2-flex',
            'black-forest-labs/flux/flux-2-klein-4b',
            'black-forest-labs/flux/flux-2-klein-9b',
            'black-forest-labs/flux-tools/outpainting-v1',
            'black-forest-labs/flux-tools/erase-v1',
            'black-forest-labs/flux-tools/vto-v1',
            'black-forest-labs/flux/flux-pro-1.0-fill',
        ]);
    });

    it('has no duplicate model codes across providers', function (): void {
        $registry = app(ProviderRegistry::class);

        expect(fn () => $registry->assertUniqueModelCodes())
            ->not->toThrow(Throwable::class);
    });

    it('authorizes bfl.ai download hosts', function (): void {
        $driver = resolveBflDriver();
        $hosts = $driver->authorizedDownloadHosts();

        expect($hosts)->toContain('bfl.ai');
        expect($hosts)->toContain('delivery.bfl.ai');
    });
});

describe('BlackForestLabsProviderDriver submit', function (): void {
    it('submits with correct payload and returns queued status', function (): void {
        Http::fake([
            'api.bfl.ai/*' => Http::response([
                'id' => 'req-abc-123',
                'polling_url' => 'https://api.bfl.ai/v1/get_result?id=req-abc-123',
                'status' => 'Pending',
                'cost' => 3.0,
                'input_mp' => 1.0,
                'output_mp' => 1.0,
            ], 200),
        ]);

        $driver = resolveBflDriver();
        $modelDriver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'tok-bfl-001';

        $payload = ['prompt' => 'A test cat', 'width' => 1024, 'height' => 1024];

        $result = $driver->submit($record, $modelDriver, $payload);

        expect($result)->toBeInstanceOf(ProviderSubmissionResultData::class);
        expect($result->providerRequestId)->toBe('req-abc-123');
        expect($result->providerJobId)->toBe('req-abc-123');
        expect($result->status)->toBe(GenerationStatus::Queued);
        expect($result->meta['bfl_status'])->toBe('Pending');
        expect($result->meta['bfl_polling_url'])->toBe('https://api.bfl.ai/v1/get_result?id=req-abc-123');
        expect($result->meta['bfl_cost'])->toEqual(3.0);
        expect($result->meta)->not->toHaveKey('bfl_input_mp');
        expect($result->meta)->not->toHaveKey('bfl_output_mp');
        expect($result->price)->toBeNull();
        expect($result->priceObservation['amount_micros'])->toBe(30_000);
        expect($result->priceObservation['settled'])->toBeFalse();
    });

    it('maps Ready status to Succeeded', function (): void {
        Http::fake([
            'api.bfl.ai/*' => Http::response([
                'id' => 'req-ready',
                'polling_url' => 'https://api.bfl.ai/v1/get_result?id=req-ready',
                'status' => 'Ready',
            ], 200),
        ]);

        $driver = resolveBflDriver();
        $modelDriver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';

        $result = $driver->submit($record, $modelDriver, ['prompt' => 'test']);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
    });

    it('maps Error status to Failed', function (): void {
        Http::fake([
            'api.bfl.ai/*' => Http::response([
                'id' => 'req-error',
                'status' => 'Error',
            ], 200),
        ]);

        $driver = resolveBflDriver();
        $modelDriver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';

        $result = $driver->submit($record, $modelDriver, ['prompt' => 'test']);

        expect($result->status)->toBe(GenerationStatus::Failed);
    });

    it('maps Content Moderated to Failed', function (): void {
        Http::fake([
            'api.bfl.ai/*' => Http::response([
                'id' => 'req-moderated',
                'status' => 'Content Moderated',
            ], 200),
        ]);

        $driver = resolveBflDriver();
        $modelDriver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';

        $result = $driver->submit($record, $modelDriver, ['prompt' => 'test']);

        expect($result->status)->toBe(GenerationStatus::Failed);
    });

    it('includes webhook_secret when webhook_url is present', function (): void {
        config()->set('services.black_forest_labs.webhook_secret', 'whsec-bfl-test');

        Http::fake([
            'api.bfl.ai/*' => function (Illuminate\Http\Client\Request $request) {
                expect($request['webhook_url'])->toContain('webhooks/providers/black-forest-labs');
                expect($request['webhook_url'])->not->toContain('callback_token');
                expect($request['webhook_secret'])->toBe('whsec-bfl-test');

                return Http::response([
                    'id' => 'req-whsec',
                    'polling_url' => 'https://api.bfl.ai/v1/get_result?id=req-whsec',
                    'status' => 'Pending',
                ], 200);
            },
        ]);

        $driver = resolveBflDriver();
        $modelDriver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->callback_token = 'tok-whsec';

        $driver->submit($record, $modelDriver, ['prompt' => 'test']);

        Http::assertSentCount(1);
    });

    it('rejects submission before any provider HTTP when webhook_secret is not configured', function (): void {
        config()->set('services.black_forest_labs.webhook_secret', null);

        Http::fake();

        $driver = resolveBflDriver();
        $modelDriver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->callback_token = 'tok-nosec';

        expect(fn () => $driver->submit($record, $modelDriver, ['prompt' => 'test']))
            ->toThrow(ProviderConfigurationException::class, 'Image generation is temporarily unavailable because its provider is not configured.');

        Http::assertNothingSent();
    });

    it('throws on non-2xx responses', function (): void {
        Http::fake([
            'api.bfl.ai/*' => Http::response([
                'error' => 'Invalid API key',
            ], 401),
        ]);

        $driver = resolveBflDriver();
        $modelDriver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';

        expect(fn () => $driver->submit($record, $modelDriver, ['prompt' => 'test']))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on connection errors without leaking URL', function (): void {
        Http::fake([
            'api.bfl.ai/*' => function () {
                throw new ConnectionException(
                    'cURL error 6: Could not resolve host: api.bfl.ai?callback_token=leaked-123'
                );
            },
        ]);

        $driver = resolveBflDriver();
        $modelDriver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->callback_token = 'leaked-123';

        try {
            $driver->submit($record, $modelDriver, ['prompt' => 'test']);
        } catch (ProviderTransportException $e) {
            expect($e->getMessage())->toBe('BFL submission failed.');
            expect($e->getMessage())->not->toContain('leaked-123');
        }
    });
});

describe('BlackForestLabsProviderDriver webhook verification', function (): void {
    it('passes in local/testing without secret configured', function (): void {
        config()->set('services.black_forest_labs.webhook_secret', null);

        $driver = resolveBflDriver();
        $request = Request::create('/webhook', 'POST', [], [], [], [], '{}');

        expect(fn () => $driver->verifyWebhook($request))
            ->not->toThrow(Throwable::class);
    });

    it('rejects missing signature header', function (): void {
        config()->set('services.black_forest_labs.webhook_secret', 'whsec-test');

        $driver = resolveBflDriver();
        $request = Request::create('/webhook', 'POST', [], [], [], [], '{}');

        expect(fn () => $driver->verifyWebhook($request))
            ->toThrow(ProviderResponseException::class, 'Missing BFL webhook signature header.');
    });

    it('rejects invalid signature format', function (): void {
        config()->set('services.black_forest_labs.webhook_secret', 'whsec-test');

        $driver = resolveBflDriver();
        $request = Request::create('/webhook', 'POST', [], [], [], [
            'HTTP_X-BFL-Signature' => 'invalid-format',
        ], '{}');

        expect(fn () => $driver->verifyWebhook($request))
            ->toThrow(ProviderResponseException::class, 'BFL webhook signature header has invalid format');
    });

    it('rejects wrong signature hash', function (): void {
        config()->set('services.black_forest_labs.webhook_secret', 'whsec-test');

        $driver = resolveBflDriver();
        $request = Request::create('/webhook', 'POST', [], [], [], [
            'HTTP_X-BFL-Signature' => 'sha256=deadbeef',
        ], '{"status":"Ready"}');

        expect(fn () => $driver->verifyWebhook($request))
            ->toThrow(ProviderResponseException::class, 'Invalid BFL webhook signature.');
    });

    it('accepts valid sha256 signature', function (): void {
        $secret = 'whsec-test';
        config()->set('services.black_forest_labs.webhook_secret', $secret);

        $body = '{"id":"req-123","status":"Ready"}';
        $expected = hash_hmac('sha256', $body, $secret);
        $signatureHeader = 'sha256='.$expected;

        $driver = resolveBflDriver();
        $request = Request::create('/webhook', 'POST', [], [], [], [
            'HTTP_X-BFL-Signature' => $signatureHeader,
        ], $body);

        expect(fn () => $driver->verifyWebhook($request))
            ->not->toThrow(Throwable::class);
    });
});

describe('BlackForestLabsProviderDriver polling', function (): void {
    it('returns envelope from polling endpoint', function (): void {
        Http::fake([
            'api.bfl.ai/v1/get_result*' => Http::response([
                'id' => 'req-poll',
                'status' => 'Processing',
            ], 200),
        ]);

        $driver = resolveBflDriver();

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->provider = 'black-forest-labs';
        $record->provider_driver = BlackForestLabsProviderDriver::class;
        $record->model_driver = Flux2Max::class;
        $record->provider_job_id = 'req-poll';
        $record->callback_token = 'tok-poll';

        $result = $driver->poll($record);

        expect($result)->toBeInstanceOf(ProviderWebhookEnvelopeData::class);
        expect($result->providerRequestId)->toBe('req-poll');
        expect($result->callbackToken)->toBe('tok-poll');
        expect($result->payload['status'])->toBe('Processing');
    });

    it('returns empty envelope when no provider job id', function (): void {
        $driver = resolveBflDriver();

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';

        $result = $driver->poll($record);

        expect($result->payload)->toHaveKey('error');
    });

    it('throws on non-2xx polling response', function (): void {
        Http::fake([
            'api.bfl.ai/v1/get_result*' => Http::response('', 500),
        ]);

        $driver = resolveBflDriver();

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->provider_job_id = 'req-broken';

        expect(fn () => $driver->poll($record))
            ->toThrow(ProviderResponseException::class);
    });
});

describe('BlackForestLabsProviderDriver parseWebhook', function (): void {
    it('parses webhook payload correctly', function (): void {
        $driver = resolveBflDriver();
        $request = Request::create(
            '/api/v1/webhooks/providers/black-forest-labs?callback_token=tok-parse',
            'POST',
            [],
            [],
            [],
            [],
            json_encode(['id' => 'req-wh', 'status' => 'Ready', 'result' => ['sample' => 'https://delivery.bfl.ai/img.png']]),
        );

        $result = $driver->parseWebhook($request);

        expect($result)->toBeInstanceOf(ProviderWebhookEnvelopeData::class);
        expect($result->providerRequestId)->toBe('req-wh');
        expect($result->callbackToken)->toBeNull();
        expect($result->payload['status'])->toBe('Ready');
    });
});

describe('Flux2Max payload mapping', function (): void {
    it('maps single input image', function (): void {
        Http::fake([
            'https://example.com/img1.jpg' => Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $driver = app(Flux2Max::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux/flux-2-max',
            prompt: 'A cat',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/img1.jpg',
                ),
            ],
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('input_image');
        expect($payload['input_image'])->toStartWith('data:image/png;base64,');
        expect($payload)->not->toHaveKey('input_image_2');
    });

    it('maps multiple input images up to max', function (): void {
        Http::fake([
            'https://example.com/img1.jpg' => Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
            'https://example.com/img2.jpg' => Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
        ] + array_fill_keys(
            array_map(fn (int $i): string => "https://example.com/img{$i}.jpg", range(3, 10)),
            Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
        ));

        $driver = app(Flux2Max::class);
        $images = [];
        for ($i = 1; $i <= 10; $i++) {
            $images[] = new InputImageData(
                type: InputImageType::Url,
                payload: "https://example.com/img{$i}.jpg",
            );
        }

        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux/flux-2-max',
            prompt: 'A cat',
            webhookUrl: 'https://example.com/webhook',
            inputImages: $images,
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('input_image');
        expect($payload['input_image'])->toStartWith('data:image/png;base64,');
        expect($payload)->toHaveKey('input_image_8');
        expect($payload['input_image_8'])->toStartWith('data:image/png;base64,');
        expect($payload)->not->toHaveKey('input_image_9');
    });

    it('sends safety_tolerance and seed when set', function (): void {
        $driver = app(Flux2Max::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux/flux-2-max',
            prompt: 'A cat',
            webhookUrl: 'https://example.com/webhook',
            modelSettings: ['seed' => 42, 'safety_tolerance' => 3],
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['seed'])->toBe(42);
        expect($payload['safety_tolerance'])->toBe(3);
    });
});

describe('Flux2Flex payload mapping', function (): void {
    it('sends guidance, steps, and prompt_upsampling when set', function (): void {
        $driver = app(Flux2Flex::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux/flux-2-flex',
            prompt: 'A poster with text',
            webhookUrl: 'https://example.com/webhook',
            modelSettings: [
                'guidance' => 7.5,
                'steps' => 40,
                'prompt_upsampling' => false,
            ],
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['guidance'])->toBe(7.5);
        expect($payload['steps'])->toBe(40);
        expect($payload['prompt_upsampling'])->toBeFalse();
    });

    it('uses default guidance and steps when not set', function (): void {
        $driver = app(Flux2Flex::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux/flux-2-flex',
            prompt: 'A poster with text',
            webhookUrl: 'https://example.com/webhook',
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['guidance'])->toBe(5.0);
        expect($payload['steps'])->toBe(50);
        expect($payload['prompt_upsampling'])->toBeTrue();
    });
});

describe('FluxOutpaintingV1 payload mapping', function (): void {
    it('requires an input image', function (): void {
        $driver = app(FluxOutpaintingV1::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux-tools/outpainting-v1',
            prompt: '',
            webhookUrl: 'https://example.com/webhook',
        );

        $normalized = $driver->normalizeRequest($request);

        expect(fn () => $driver->buildProviderPayload($normalized))
            ->toThrow(ProviderResponseException::class, 'Outpainting requires exactly one input image.');
    });

    it('rejects more than one input image', function (): void {
        $driver = app(FluxOutpaintingV1::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux-tools/outpainting-v1',
            prompt: '',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(type: InputImageType::Url, payload: 'https://example.com/img1.jpg'),
                new InputImageData(type: InputImageType::Url, payload: 'https://example.com/img2.jpg'),
            ],
        );

        $normalized = $driver->normalizeRequest($request);

        expect(fn () => $driver->buildProviderPayload($normalized))
            ->toThrow(ProviderResponseException::class, 'Outpainting requires exactly one input image.');
    });

    it('uses auto_crop default of false', function (): void {
        Http::fake([
            'https://example.com/img.jpg' => Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $driver = app(FluxOutpaintingV1::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux-tools/outpainting-v1',
            prompt: '',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/img.jpg',
                ),
            ],
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['auto_crop'])->toBeFalse();
    });

    it('uses safety_tolerance default of 2', function (): void {
        Http::fake([
            'https://example.com/img.jpg' => Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $driver = app(FluxOutpaintingV1::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux-tools/outpainting-v1',
            prompt: '',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/img.jpg',
                ),
            ],
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['safety_tolerance'])->toBe(2);
    });
});

describe('FluxEraseV1 payload mapping', function (): void {
    it('requires two input images', function (): void {
        $driver = app(FluxEraseV1::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux-tools/erase-v1',
            prompt: '',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/img.jpg',
                ),
            ],
        );

        $normalized = $driver->normalizeRequest($request);

        expect(fn () => $driver->buildProviderPayload($normalized))
            ->toThrow(ProviderResponseException::class, 'Erase requires exactly two input images');
    });

    it('rejects more than two input images', function (): void {
        $driver = app(FluxEraseV1::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux-tools/erase-v1',
            prompt: '',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(type: InputImageType::Url, payload: 'https://example.com/img1.jpg'),
                new InputImageData(type: InputImageType::Url, payload: 'https://example.com/img2.jpg'),
                new InputImageData(type: InputImageType::Url, payload: 'https://example.com/img3.jpg'),
            ],
        );

        $normalized = $driver->normalizeRequest($request);

        expect(fn () => $driver->buildProviderPayload($normalized))
            ->toThrow(ProviderResponseException::class, 'Erase requires exactly two input images');
    });

    it('uses dilate_pixels default of 10', function (): void {
        Http::fake([
            'https://example.com/image.jpg' => Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
            'https://example.com/mask.jpg' => Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $driver = app(FluxEraseV1::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux-tools/erase-v1',
            prompt: '',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/image.jpg',
                ),
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/mask.jpg',
                ),
            ],
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['dilate_pixels'])->toBe(10);
    });
});

describe('FluxVtoV1 payload mapping', function (): void {
    it('requires two input images for person and garment', function (): void {
        $driver = app(FluxVtoV1::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux-tools/vto-v1',
            prompt: 'A person wearing a garment',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/person.jpg',
                ),
            ],
        );

        $normalized = $driver->normalizeRequest($request);

        expect(fn () => $driver->buildProviderPayload($normalized))
            ->toThrow(ProviderResponseException::class, 'VTO requires exactly two input images');
    });

    it('rejects more than two input images', function (): void {
        $driver = app(FluxVtoV1::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux-tools/vto-v1',
            prompt: 'A person wearing a garment',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(type: InputImageType::Url, payload: 'https://example.com/person.jpg'),
                new InputImageData(type: InputImageType::Url, payload: 'https://example.com/garment.jpg'),
                new InputImageData(type: InputImageType::Url, payload: 'https://example.com/extra.jpg'),
            ],
        );

        $normalized = $driver->normalizeRequest($request);

        expect(fn () => $driver->buildProviderPayload($normalized))
            ->toThrow(ProviderResponseException::class, 'VTO requires exactly two input images');
    });

    it('maps person and garment fields correctly', function (): void {
        Http::fake([
            'https://example.com/person.jpg' => Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
            'https://example.com/garment.jpg' => Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $driver = app(FluxVtoV1::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux-tools/vto-v1',
            prompt: 'A person wearing a garment',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/person.jpg',
                ),
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/garment.jpg',
                ),
            ],
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['person'])->toStartWith('data:image/png;base64,');
        expect($payload['garment'])->toStartWith('data:image/png;base64,');
    });
});

describe('FluxPro10Fill payload mapping', function (): void {
    it('requires two input images', function (): void {
        $driver = app(FluxPro10Fill::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux/flux-pro-1.0-fill',
            prompt: '',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/img.jpg',
                ),
            ],
        );

        $normalized = $driver->normalizeRequest($request);

        expect(fn () => $driver->buildProviderPayload($normalized))
            ->toThrow(ProviderResponseException::class, 'FLUX.1 Fill requires exactly two input images');
    });

    it('rejects more than two input images', function (): void {
        $driver = app(FluxPro10Fill::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux/flux-pro-1.0-fill',
            prompt: '',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(type: InputImageType::Url, payload: 'https://example.com/img1.jpg'),
                new InputImageData(type: InputImageType::Url, payload: 'https://example.com/img2.jpg'),
                new InputImageData(type: InputImageType::Url, payload: 'https://example.com/img3.jpg'),
            ],
        );

        $normalized = $driver->normalizeRequest($request);

        expect(fn () => $driver->buildProviderPayload($normalized))
            ->toThrow(ProviderResponseException::class, 'FLUX.1 Fill requires exactly two input images');
    });

    it('sends steps and guidance when set', function (): void {
        Http::fake([
            'https://example.com/image.jpg' => Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
            'https://example.com/mask.jpg' => Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $driver = app(FluxPro10Fill::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux/flux-pro-1.0-fill',
            prompt: 'A red car',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/image.jpg',
                ),
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/mask.jpg',
                ),
            ],
            modelSettings: ['steps' => 30, 'guidance' => 75.0],
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['steps'])->toBe(30);
        expect($payload['guidance'])->toBe(75.0);
    });
});

describe('lifecycle interpretation', function (): void {
    it('returns Succeeded with response for Ready payload', function (): void {
        $driver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->request_payload = ['prompt' => 'A cat', 'width' => 1024, 'height' => 1024];

        $update = $driver->interpretLifecyclePayload([
            'id' => 'req-lifecycle',
            'status' => 'Ready',
            'result' => ['sample' => 'https://delivery.bfl.ai/img.png'],
            'cost' => 7.0,
            'output_mp' => 1.0,
            'input_mp' => 0.0,
        ], $record);

        expect($update->status)->toBe(GenerationStatus::Succeeded);
        expect($update->response)->toBeInstanceOf(ImageGenerationResponseData::class);
        expect($update->response->images)->toHaveCount(1);
        expect($update->response->images[0]->sourceUrl)->toBe('https://delivery.bfl.ai/img.png');
        expect($update->price)->not->toBeNull();
        expect($update->price->source)->toBe('provider');
        expect($update->price->amountMicros)->toBe(70_000);
    });

    it('returns Failed with failure data for Error payload', function (): void {
        $driver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';

        $update = $driver->interpretLifecyclePayload([
            'id' => 'req-err',
            'status' => 'Error',
            'error' => 'NSFW content detected',
        ], $record);

        expect($update->status)->toBe(GenerationStatus::Failed);
        expect($update->failure)->not->toBeNull();
        expect($update->failure->code)->toBe('bfl_error');
        expect($update->failure->message)->toBe('Image generation failed');
        expect($update->failure->message)->not->toContain('NSFW');
    });

    it('returns Processing status for In Progress', function (): void {
        $driver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';

        $update = $driver->interpretLifecyclePayload(['status' => 'In Progress'], $record);

        expect($update->status)->toBe(GenerationStatus::Processing);
    });

    it('returns Queued status for Pending', function (): void {
        $driver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';

        $update = $driver->interpretLifecyclePayload(['status' => 'Pending'], $record);

        expect($update->status)->toBe(GenerationStatus::Queued);
    });
});

describe('pricing calculations', function (): void {
    it('Flux2Max charges $0.07 for first output MP plus $0.03 for additional and input', function (): void {
        $driver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->effective_payload = ['dimensions' => ['width' => 768, 'height' => 768]];

        $response = new ImageGenerationResponseData(
            model: 'black-forest-labs/flux/flux-2-max',
            provider: 'black-forest-labs',
            prompt: 'test',
            images: [new GeneratedImageData(null, 'image/jpeg', null, 'https://example.com/img.jpg', null, 'jpeg')],
            format: 'jpeg',
        );

        $price = $driver->getPrice($record, $response, []);

        expect($price)->not->toBeNull();
        expect($price->amountMicros)->toBe(70_000);
        expect($price->breakdown['first_output_mp_micros'])->toBe(70_000);
        expect($price->breakdown['additional_output_mp_micros'])->toBe(30_000);
        expect($price->breakdown['input_mp_micros'])->toBe(30_000);
    });

    it('Flux2Pro charges $0.03 for first output MP plus $0.015 for additional and input', function (): void {
        $driver = app(Flux2Pro::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-pro';
        $record->effective_payload = ['dimensions' => ['width' => 768, 'height' => 768]];

        $response = new ImageGenerationResponseData(
            model: 'black-forest-labs/flux/flux-2-pro',
            provider: 'black-forest-labs',
            prompt: 'test',
            images: [new GeneratedImageData(null, 'image/jpeg', null, 'https://example.com/img.jpg', null, 'jpeg')],
            format: 'jpeg',
        );

        $price = $driver->getPrice($record, $response, []);

        expect($price)->not->toBeNull();
        expect($price->source)->toBe('calculated');
        expect($price->breakdown['first_output_mp_micros'])->toBe(30_000);
        expect($price->breakdown['additional_output_mp_micros'])->toBe(15_000);
        expect($price->breakdown['input_mp_micros'])->toBe(15_000);
    });

    it('Flux2Pro includes input MP charge when input images present', function (): void {
        $driver = app(Flux2Pro::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-pro';
        $record->effective_payload = [
            'dimensions' => ['width' => 1024, 'height' => 1024],
            'input_images' => [['type' => 'url', 'payload' => 'https://example.com/ref.jpg']],
        ];

        $response = new ImageGenerationResponseData(
            model: 'black-forest-labs/flux/flux-2-pro',
            provider: 'black-forest-labs',
            prompt: 'test',
            images: [new GeneratedImageData(null, 'image/jpeg', null, 'https://example.com/img.jpg', null, 'jpeg')],
            format: 'jpeg',
        );

        $price = $driver->getPrice($record, $response, []);

        expect($price)->not->toBeNull();
        expect($price->breakdown['input_mp_micros'])->toBe(15_000);
        expect($price->breakdown['input_mp'])->toBeGreaterThan(0);
    });

    it('uses provider cost from rawPayload when available', function (): void {
        $driver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';

        $response = new ImageGenerationResponseData(
            model: 'black-forest-labs/flux/flux-2-max',
            provider: 'black-forest-labs',
            prompt: 'test',
            images: [new GeneratedImageData(null, 'image/jpeg', null, 'https://example.com/img.jpg', null, 'jpeg')],
            format: 'jpeg',
        );

        $price = $driver->getPrice($record, $response, ['cost' => 7.0, 'input_mp' => 0.0, 'output_mp' => 1.0]);

        expect($price)->not->toBeNull();
        expect($price->source)->toBe('provider');
        expect($price->amountMicros)->toBe(70_000);
        expect($price->currency)->toBe('USD');
        expect($price->breakdown)->toBe(['bfl_cost_credits' => 7.0]);
    });

    it('Flux2Flex charges $0.05 per MP for both output and input', function (): void {
        $driver = app(Flux2Flex::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-flex';
        $record->effective_payload = [
            'dimensions' => ['width' => 1024, 'height' => 1024],
            'input_images' => [['type' => 'url', 'payload' => 'https://example.com/ref.jpg']],
        ];

        $response = new ImageGenerationResponseData(
            model: 'black-forest-labs/flux/flux-2-flex',
            provider: 'black-forest-labs',
            prompt: 'test',
            images: [new GeneratedImageData(null, 'image/jpeg', null, 'https://example.com/img.jpg', null, 'jpeg')],
            format: 'jpeg',
        );

        $price = $driver->getPrice($record, $response, []);

        expect($price)->not->toBeNull();
        expect($price->breakdown['per_mp_micros'])->toBe(50_000);
        expect($price->breakdown['output_cost_micros'])->toBeGreaterThan(0);
        expect($price->breakdown['input_cost_micros'])->toBeGreaterThan(0);
    });

    it('Flux2Klein4b uses first MP pricing correctly', function (): void {
        $driver = app(Flux2Klein4b::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-klein-4b';
        $record->request_payload = ['prompt' => 'test', 'width' => 1024, 'height' => 1024];

        $response = new ImageGenerationResponseData(
            model: 'black-forest-labs/flux/flux-2-klein-4b',
            provider: 'black-forest-labs',
            prompt: 'test',
            images: [new GeneratedImageData(null, 'image/jpeg', null, 'https://example.com/img.jpg', null, 'jpeg')],
            format: 'jpeg',
        );

        $price = $driver->getPrice($record, $response, []);

        expect($price)->not->toBeNull();
        expect($price->breakdown['first_output_mp_micros'])->toBe(14_000);
    });

    it('FluxOutpaintingV1 high mode charges $0.10 per output MP', function (): void {
        $driver = app(FluxOutpaintingV1::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux-tools/outpainting-v1';
        $record->request_payload = ['width' => 1024, 'height' => 1024];
        $record->effective_payload = ['model_settings' => ['mode' => 'high']];

        $response = new ImageGenerationResponseData(
            model: 'black-forest-labs/flux-tools/outpainting-v1',
            provider: 'black-forest-labs',
            prompt: '',
            images: [new GeneratedImageData(null, 'image/png', null, 'https://example.com/img.png', null, 'png')],
            format: 'png',
        );

        $price = $driver->getPrice($record, $response, []);

        expect($price)->not->toBeNull();
        expect($price->breakdown['mode'])->toBe('high');
        expect($price->breakdown['per_output_mp_micros'])->toBe(100_000);
    });

    it('FluxOutpaintingV1 fast mode uses first/additional MP pricing', function (): void {
        $driver = app(FluxOutpaintingV1::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux-tools/outpainting-v1';
        $record->request_payload = ['width' => 1024, 'height' => 1024];
        $record->effective_payload = ['model_settings' => ['mode' => 'fast']];

        $response = new ImageGenerationResponseData(
            model: 'black-forest-labs/flux-tools/outpainting-v1',
            provider: 'black-forest-labs',
            prompt: '',
            images: [new GeneratedImageData(null, 'image/png', null, 'https://example.com/img.png', null, 'png')],
            format: 'png',
        );

        $price = $driver->getPrice($record, $response, []);

        expect($price)->not->toBeNull();
        expect($price->breakdown['mode'])->toBe('fast');
        expect($price->breakdown['first_output_mp_micros'])->toBe(45_000);
        expect($price->breakdown['additional_output_mp_micros'])->toBe(6_000);
    });

    it('returns null when no images in response', function (): void {
        $driver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';

        $response = new ImageGenerationResponseData(
            model: 'black-forest-labs/flux/flux-2-max',
            provider: 'black-forest-labs',
            prompt: 'test',
            images: [],
            format: 'jpeg',
        );

        $price = $driver->getPrice($record, $response, []);

        expect($price)->toBeNull();
    });
});

describe('format defaults', function (): void {
    it('Flux2Max defaults to jpeg', function (): void {
        $driver = app(Flux2Max::class);
        expect($driver->defaultValues()['format'])->toBe('jpeg');
    });

    it('Flux2Pro defaults to jpeg', function (): void {
        $driver = app(Flux2Pro::class);
        expect($driver->defaultValues()['format'])->toBe('jpeg');
    });

    it('Flux2Flex defaults to jpeg', function (): void {
        $driver = app(Flux2Flex::class);
        expect($driver->defaultValues()['format'])->toBe('jpeg');
    });

    it('FluxOutpaintingV1 defaults to png', function (): void {
        $driver = app(FluxOutpaintingV1::class);
        expect($driver->defaultValues()['format'])->toBe('png');
    });

    it('FluxEraseV1 defaults to png', function (): void {
        $driver = app(FluxEraseV1::class);
        expect($driver->defaultValues()['format'])->toBe('png');
    });
});

describe('BFL format resolution', function (): void {
    it('sends jpeg upstream for canonical jpeg', function (): void {
        $driver = app(Flux2Max::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux/flux-2-max',
            prompt: 'A cat',
            webhookUrl: 'https://example.com/webhook',
            format: 'jpeg',
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['output_format'])->toBe('jpeg');
        expect($payload['output_format'])->not->toBe('jpg');
    });

    it('sends webp upstream for canonical webp on Flux2Max', function (): void {
        $driver = app(Flux2Max::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux/flux-2-max',
            prompt: 'A cat',
            webhookUrl: 'https://example.com/webhook',
            format: 'webp',
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['output_format'])->toBe('webp');
    });

    it('sends png upstream for canonical png on Flux2Max', function (): void {
        $driver = app(Flux2Max::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux/flux-2-max',
            prompt: 'A cat',
            webhookUrl: 'https://example.com/webhook',
            format: 'png',
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['output_format'])->toBe('png');
    });

    it('clamps webp to png upstream for FluxEraseV1 but preserves webp in canonical payload', function (): void {
        Http::fake([
            'https://example.com/image.jpg' => Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
            'https://example.com/mask.jpg' => Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $driver = app(FluxEraseV1::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux-tools/erase-v1',
            prompt: '',
            webhookUrl: 'https://example.com/webhook',
            format: 'webp',
            inputImages: [
                new InputImageData(type: InputImageType::Url, payload: 'https://example.com/image.jpg'),
                new InputImageData(type: InputImageType::Url, payload: 'https://example.com/mask.jpg'),
            ],
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['output_format'])->toBe('png');
        expect($normalized->format)->toBe('webp');
    });

    it('clamps webp to png upstream for FluxOutpaintingV1 but preserves webp in canonical payload', function (): void {
        Http::fake([
            'https://example.com/img.jpg' => Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $driver = app(FluxOutpaintingV1::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux-tools/outpainting-v1',
            prompt: '',
            webhookUrl: 'https://example.com/webhook',
            format: 'webp',
            inputImages: [
                new InputImageData(type: InputImageType::Url, payload: 'https://example.com/img.jpg'),
            ],
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['output_format'])->toBe('png');
        expect($normalized->format)->toBe('webp');
    });

    it('sends jpeg upstream for FluxEraseV1 with explicit jpeg', function (): void {
        Http::fake([
            'https://example.com/image.jpg' => Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
            'https://example.com/mask.jpg' => Http::response(
                base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg=='),
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $driver = app(FluxEraseV1::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux-tools/erase-v1',
            prompt: '',
            webhookUrl: 'https://example.com/webhook',
            format: 'jpeg',
            inputImages: [
                new InputImageData(type: InputImageType::Url, payload: 'https://example.com/image.jpg'),
                new InputImageData(type: InputImageType::Url, payload: 'https://example.com/mask.jpg'),
            ],
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['output_format'])->toBe('jpeg');
        expect($payload['output_format'])->not->toBe('jpg');
    });
});

describe('safety_tolerance schema', function (): void {
    it('all models default safety_tolerance to 2 with range [0, 6]', function (): void {
        $models = [
            Flux2Max::class,
            Flux2Pro::class,
            Flux2Flex::class,
            Flux2Klein4b::class,
            Flux2Klein9b::class,
            FluxOutpaintingV1::class,
            FluxEraseV1::class,
            FluxVtoV1::class,
            FluxPro10Fill::class,
        ];

        foreach ($models as $class) {
            $schema = app($class)->modelSettingsSchema();
            expect($schema['safety_tolerance']['default'] ?? null)->toBe(2, "{$class} safety_tolerance default should be 2");
            expect($schema['safety_tolerance']['range'] ?? null)->toBe([0, 6], "{$class} safety_tolerance range should be [0, 6]");
        }
    });

    it('rejects safety_tolerance below 0', function (): void {
        $driver = app(Flux2Max::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux/flux-2-max',
            prompt: 'A cat',
            webhookUrl: 'https://example.com/webhook',
            modelSettings: ['safety_tolerance' => -1],
        );

        expect(fn () => $driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('rejects safety_tolerance above 6', function (): void {
        $driver = app(Flux2Max::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux/flux-2-max',
            prompt: 'A cat',
            webhookUrl: 'https://example.com/webhook',
            modelSettings: ['safety_tolerance' => 7],
        );

        expect(fn () => $driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('accepts safety_tolerance within valid range [0, 6]', function (int $value): void {
        $driver = app(Flux2Max::class);
        $request = new ImageGenerationRequestData(
            model: 'black-forest-labs/flux/flux-2-max',
            prompt: 'A cat',
            webhookUrl: 'https://example.com/webhook',
            modelSettings: ['safety_tolerance' => $value],
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['safety_tolerance'])->toBe($value);
    })->with([0, 1, 2, 3, 4, 5, 6]);
});

describe('webhook callback token removed', function (): void {
    it('parseWebhook returns null callbackToken regardless of query string', function (): void {
        config()->set('app.url', 'https://envai.example.com');

        $driver = resolveBflDriver();
        $request = Request::create(
            '/api/v1/webhooks/providers/black-forest-labs?callback_token=tok-evil',
            'POST',
            [],
            [],
            [],
            [],
            json_encode(['id' => 'req-wh', 'status' => 'Ready', 'result' => ['sample' => 'https://delivery.bfl.ai/img.png']]),
        );

        $result = $driver->parseWebhook($request);

        expect($result->callbackToken)->toBeNull();
    });

    it('buildWebhookUrl does not include callback_token query parameter', function (): void {
        config()->set('app.url', 'https://envai.example.com');

        Http::fake([
            'api.bfl.ai/*' => function (Illuminate\Http\Client\Request $request) {
                expect($request['webhook_url'] ?? null)->toBe('https://envai.example.com/api/v1/webhooks/providers/black-forest-labs');
                expect($request['webhook_url'] ?? null)->not->toContain('callback_token');

                return Http::response([
                    'id' => 'req-no-token',
                    'polling_url' => 'https://api.bfl.ai/v1/get_result?id=req-no-token',
                    'status' => 'Pending',
                ], 200);
            },
        ]);

        $driver = resolveBflDriver();
        $modelDriver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->callback_token = 'tok-should-not-appear';

        $driver->submit($record, $modelDriver, ['prompt' => 'test']);

        Http::assertSentCount(1);
    });
});

describe('Ready without valid image URL does not finalize as success', function (): void {
    it('treats Ready with no result as Processing', function (): void {
        $driver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->request_payload = ['prompt' => 'A cat'];

        $update = $driver->interpretLifecyclePayload([
            'id' => 'req-no-result',
            'status' => 'Ready',
        ], $record);

        expect($update->status)->toBe(GenerationStatus::Processing);
        expect($update->meta['bfl_warning'] ?? null)->toContain('no valid output URLs');
    });

    it('treats Ready with empty result as Processing', function (): void {
        $driver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->request_payload = ['prompt' => 'A cat'];

        $update = $driver->interpretLifecyclePayload([
            'id' => 'req-empty-result',
            'status' => 'Ready',
            'result' => [],
        ], $record);

        expect($update->status)->toBe(GenerationStatus::Processing);
        expect($update->meta['bfl_warning'] ?? null)->toContain('no valid output URLs');
    });

    it('treats Ready with non-HTTPS URL as Processing', function (): void {
        $driver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->request_payload = ['prompt' => 'A cat'];

        $update = $driver->interpretLifecyclePayload([
            'id' => 'req-http',
            'status' => 'Ready',
            'result' => ['sample' => 'http://delivery.bfl.ai/img.png'],
        ], $record);

        expect($update->status)->toBe(GenerationStatus::Processing);
        expect($update->meta['bfl_warning'] ?? null)->toContain('no valid output URLs');
    });

    it('treats Ready with non-BFL host URL as Processing', function (): void {
        $driver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->request_payload = ['prompt' => 'A cat'];

        $update = $driver->interpretLifecyclePayload([
            'id' => 'req-wrong-host',
            'status' => 'Ready',
            'result' => ['sample' => 'https://evil.example.com/img.png'],
        ], $record);

        expect($update->status)->toBe(GenerationStatus::Processing);
        expect($update->meta['bfl_warning'] ?? null)->toContain('no valid output URLs');
    });

    it('treats Ready with malformed URL as Processing', function (): void {
        $driver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->request_payload = ['prompt' => 'A cat'];

        $update = $driver->interpretLifecyclePayload([
            'id' => 'req-bad-url',
            'status' => 'Ready',
            'result' => ['sample' => 'not-a-valid-url'],
        ], $record);

        expect($update->status)->toBe(GenerationStatus::Processing);
        expect($update->meta['bfl_warning'] ?? null)->toContain('no valid output URLs');
    });

    it('succeeds with valid HTTPS BFL delivery URL', function (): void {
        $driver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->request_payload = ['prompt' => 'A cat'];

        $update = $driver->interpretLifecyclePayload([
            'id' => 'req-valid',
            'status' => 'Ready',
            'result' => ['sample' => 'https://delivery.bfl.ai/img.png'],
            'cost' => 3.0,
        ], $record);

        expect($update->status)->toBe(GenerationStatus::Succeeded);
        expect($update->response)->toBeInstanceOf(ImageGenerationResponseData::class);
        expect($update->response->images)->toHaveCount(1);
    });

    it('succeeds with valid HTTPS result.url', function (): void {
        $driver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->request_payload = ['prompt' => 'A cat'];

        $update = $driver->interpretLifecyclePayload([
            'id' => 'req-valid-url',
            'status' => 'Ready',
            'result' => ['url' => 'https://delivery.bfl.ai/img.png'],
            'cost' => 3.0,
        ], $record);

        expect($update->status)->toBe(GenerationStatus::Succeeded);
        expect($update->response)->toBeInstanceOf(ImageGenerationResponseData::class);
        expect($update->response->images)->toHaveCount(1);
    });

    it('filters invalid URLs and succeeds if at least one valid URL remains', function (): void {
        $driver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->request_payload = ['prompt' => 'A cat'];

        $update = $driver->interpretLifecyclePayload([
            'id' => 'req-mixed',
            'status' => 'Ready',
            'result' => [
                'images' => [
                    'http://evil.example.com/bad.png',
                    'https://delivery.bfl.ai/good.png',
                ],
            ],
            'cost' => 3.0,
        ], $record);

        expect($update->status)->toBe(GenerationStatus::Succeeded);
        expect($update->response->images)->toHaveCount(1);
        expect($update->response->images[0]->sourceUrl)->toBe('https://delivery.bfl.ai/good.png');
    });

    it('does not finalize request when submit returns Ready without valid output URLs', function (): void {
        Event::fake();
        Storage::fake('local');

        Http::fake([
            'api.bfl.ai/*' => Http::response([
                'id' => 'req-ready-no-result',
                'status' => 'Ready',
                'result' => [],
            ], 200),
        ]);

        $action = app(Generate::class);

        $data = new ImageGenerationRequestData(
            model: 'flux/flux-2-max',
            prompt: 'A cat',
            webhookUrl: 'https://example.com/webhook',
            providers: ['black-forest-labs'],
        );

        $record = $action->handle($data, [
            'model' => 'flux/flux-2-max',
            'providers' => ['black-forest-labs'],
            'prompt' => 'A cat',
            'webhook_url' => 'https://example.com/webhook',
        ], bflProjectContext());

        $record->refresh();

        expect($record->status)->toBe(GenerationStatus::Processing);
        expect($record->completed_at)->toBeNull();
        expect($record->next_poll_at)->not->toBeNull();

        $attempt = ImageGenerationAttemptRecord::query()
            ->where('request_id', (string) $record->getKey())
            ->first();

        expect($attempt)->not->toBeNull();
        expect($attempt->status)->toBe(GenerationStatus::Processing);
        expect($attempt->completed_at)->toBeNull();
        expect($attempt->next_poll_at)->not->toBeNull();
        expect($attempt->provider_job_id)->toBe('req-ready-no-result');

        Event::assertNotDispatched(ImageGenerationFinalized::class);
    });
});

describe('fallback path nonterminal Ready guard', function (): void {
    it('does not finalize request when BFL fallback submit returns Ready without valid output', function (): void {
        Event::fake();
        Storage::fake('local');

        $project = Project::factory()->create();
        $apiKey = ApiKey::factory()->for($project)->create();

        $record = new ImageGenerationRequestRecord;
        $record->project_id = (string) $project->getKey();
        $record->api_key_id = (string) $apiKey->getKey();
        $record->model = 'flux/flux-2-max';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'fallback-test-token';
        $record->provider = 'black-forest-labs';
        $record->provider_driver = BlackForestLabsProviderDriver::class;
        $record->model_driver = Flux2Max::class;
        $record->allowed_providers = ['black-forest-labs'];
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->request_payload = ['model' => 'flux/flux-2-max', 'prompt' => 'A cat', 'webhook_url' => 'https://example.com/webhook'];
        $record->effective_payload = ['prompt' => 'A cat'];
        assignGenerationDeadline($record);
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 2;
        $attempt->provider = 'black-forest-labs';
        $attempt->model = 'black-forest-labs/flux/flux-2-max';
        $attempt->canonical_model = 'flux/flux-2-max';
        $attempt->provider_driver = BlackForestLabsProviderDriver::class;
        $attempt->model_driver = Flux2Max::class;
        $attempt->callback_token = 'fallback-test-token';
        $attempt->status = GenerationStatus::Accepted;
        $attempt->request_payload = ['model' => 'flux/flux-2-max', 'prompt' => 'A cat', 'webhook_url' => 'https://example.com/webhook'];
        $attempt->effective_payload = ['prompt' => 'A cat'];
        $attempt->save();

        $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

        Http::fake([
            'api.bfl.ai/*' => Http::response([
                'id' => 'fallback-ready-empty',
                'status' => 'Ready',
                'result' => [],
            ], 200),
        ]);

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(
            app(ProviderRegistry::class),
            app(DtoRehydrationHelper::class),
            app(ResultFinalizer::class),
            app(FallbackOrchestrator::class),
            app(StateTransitionService::class),
            app(ProviderEventRecorder::class),
        );

        $attempt->refresh();
        expect($attempt->status)->toBe(GenerationStatus::Processing);
        expect($attempt->completed_at)->toBeNull();
        expect($attempt->next_poll_at)->not->toBeNull();

        $record->refresh();
        expect($record->status)->toBe(GenerationStatus::Processing);
        expect($record->completed_at)->toBeNull();
        expect($record->next_poll_at)->not->toBeNull();

        Event::assertNotDispatched(ImageGenerationFinalized::class);
    });

    it('preserves explicit provider cost on failure without catalog fallback', function (): void {
        $driver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->request_payload = ['prompt' => 'A cat'];

        $pricedFailure = $driver->interpretLifecyclePayload([
            'id' => 'req-fail-cost',
            'status' => 'Error',
            'cost' => 7.0,
            'input_mp' => 0.0,
            'output_mp' => 1.0,
        ], $record);

        expect($pricedFailure->status)->toBe(GenerationStatus::Failed)
            ->and($pricedFailure->providerConfirmedFailure)->toBeTrue()
            ->and($pricedFailure->priceEvidenceRejected)->toBeFalse()
            ->and($pricedFailure->price)->not->toBeNull()
            ->and($pricedFailure->price?->amountMicros)->toBe(70_000)
            ->and($pricedFailure->price?->currency)->toBe('USD')
            ->and($pricedFailure->price?->source)->toBe('provider');

        $zeroFailure = $driver->interpretLifecyclePayload([
            'id' => 'req-fail-zero',
            'status' => 'Content Moderated',
            'cost' => 0,
        ], $record);

        expect($zeroFailure->status)->toBe(GenerationStatus::Failed)
            ->and($zeroFailure->providerConfirmedFailure)->toBeTrue()
            ->and($zeroFailure->priceEvidenceRejected)->toBeFalse()
            ->and($zeroFailure->price)->not->toBeNull()
            ->and($zeroFailure->price?->amountMicros)->toBe(0)
            ->and($zeroFailure->price?->currency)->toBe('USD')
            ->and($zeroFailure->price?->source)->toBe('provider');

        $absentFailure = $driver->interpretLifecyclePayload([
            'id' => 'req-fail-no-cost',
            'status' => 'Failed',
        ], $record);

        expect($absentFailure->status)->toBe(GenerationStatus::Failed)
            ->and($absentFailure->providerConfirmedFailure)->toBeTrue()
            ->and($absentFailure->priceEvidenceRejected)->toBeFalse()
            ->and($absentFailure->price)->toBeNull();

        foreach ([
            ['cost' => -1],
            ['cost' => 'not-numeric'],
            ['cost' => true],
            ['cost' => INF],
            ['cost' => 3.0, 'currency' => 'JPY'],
            ['cost' => 3.0, 'currency' => 'EUR'],
            ['currency' => 'JPY'],
        ] as $invalidPayload) {
            $invalidFailure = $driver->interpretLifecyclePayload([
                'id' => 'req-fail-invalid',
                'status' => 'Error',
                ...$invalidPayload,
            ], $record);

            expect($invalidFailure->status)->toBe(GenerationStatus::Failed)
                ->and($invalidFailure->providerConfirmedFailure)->toBeTrue()
                ->and($invalidFailure->priceEvidenceRejected)->toBeTrue()
                ->and($invalidFailure->price)->toBeNull();
        }
    });

    it('preserves explicit provider cost on immediate submit failure and leaves absent cost null', function (): void {
        config()->set('services.black_forest_labs.api_key', 'test-bfl-key');
        config()->set('services.black_forest_labs.webhook_secret', 'test-bfl-secret');
        config()->set('services.black_forest_labs.base_url', 'https://api.bfl.ai/v1');

        Http::fake([
            'api.bfl.ai/*' => Http::sequence()
                ->push(['id' => 'bfl-fail-cost', 'status' => 'Error', 'cost' => 3.5], 200)
                ->push(['id' => 'bfl-fail-zero', 'status' => 'Request Moderated', 'cost' => 0], 200)
                ->push(['id' => 'bfl-fail-absent', 'status' => 'Failed'], 200)
                ->push(['id' => 'bfl-fail-jpy', 'status' => 'Error', 'cost' => 3.0, 'currency' => 'JPY'], 200)
                ->push(['id' => 'bfl-fail-eur', 'status' => 'Error', 'cost' => 3.0, 'currency' => 'EUR'], 200),
        ]);

        $providerDriver = app(BlackForestLabsProviderDriver::class);
        $modelDriver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->request_payload = ['prompt' => 'A cat'];

        $withCost = $providerDriver->submit($record, $modelDriver, ['prompt' => 'A cat']);
        expect($withCost->status)->toBe(GenerationStatus::Failed)
            ->and($withCost->providerConfirmedFailure)->toBeTrue()
            ->and($withCost->priceEvidenceRejected)->toBeFalse()
            ->and($withCost->price?->amountMicros)->toBe(35_000)
            ->and($withCost->price?->currency)->toBe('USD')
            ->and($withCost->price?->source)->toBe('provider');

        $withZero = $providerDriver->submit($record, $modelDriver, ['prompt' => 'A cat']);
        expect($withZero->status)->toBe(GenerationStatus::Failed)
            ->and($withZero->providerConfirmedFailure)->toBeTrue()
            ->and($withZero->priceEvidenceRejected)->toBeFalse()
            ->and($withZero->price?->amountMicros)->toBe(0);

        $withoutCost = $providerDriver->submit($record, $modelDriver, ['prompt' => 'A cat']);
        expect($withoutCost->status)->toBe(GenerationStatus::Failed)
            ->and($withoutCost->providerConfirmedFailure)->toBeTrue()
            ->and($withoutCost->priceEvidenceRejected)->toBeFalse()
            ->and($withoutCost->price)->toBeNull();

        $withJpy = $providerDriver->submit($record, $modelDriver, ['prompt' => 'A cat']);
        expect($withJpy->status)->toBe(GenerationStatus::Failed)
            ->and($withJpy->providerConfirmedFailure)->toBeTrue()
            ->and($withJpy->priceEvidenceRejected)->toBeTrue()
            ->and($withJpy->price)->toBeNull();

        $withEur = $providerDriver->submit($record, $modelDriver, ['prompt' => 'A cat']);
        expect($withEur->status)->toBe(GenerationStatus::Failed)
            ->and($withEur->providerConfirmedFailure)->toBeTrue()
            ->and($withEur->priceEvidenceRejected)->toBeTrue()
            ->and($withEur->price)->toBeNull();
    });

    it('captures unsettled priceObservation on BFL ACK and rejected evidence on ACK without setting final price', function (): void {
        config()->set('services.black_forest_labs.api_key', 'test-bfl-key');
        config()->set('services.black_forest_labs.base_url', 'https://api.bfl.ai/v1');

        Http::fake([
            'api.bfl.ai/*' => Http::sequence()
                ->push(['id' => 'bfl-ack-valid', 'status' => 'Pending', 'cost' => 3.0], 200)
                ->push(['id' => 'bfl-ack-jpy', 'status' => 'Pending', 'cost' => 3.0, 'currency' => 'JPY'], 200)
                ->push(['id' => 'bfl-ack-bad', 'status' => 'Pending', 'cost' => 'not-a-number'], 200),
        ]);

        $providerDriver = app(BlackForestLabsProviderDriver::class);
        $modelDriver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->request_payload = ['prompt' => 'A cat'];

        $ackValid = $providerDriver->submit($record, $modelDriver, ['prompt' => 'A cat']);
        expect($ackValid->status)->toBe(GenerationStatus::Queued)
            ->and($ackValid->price)->toBeNull()
            ->and($ackValid->priceEvidenceRejected)->toBeFalse()
            ->and($ackValid->priceObservation)->toBe([
                'stage' => 'submit_ack',
                'settled' => false,
                'rejected' => false,
                'rejection_reason' => null,
                'amount_micros' => 30_000,
            ]);

        $ackJpy = $providerDriver->submit($record, $modelDriver, ['prompt' => 'A cat']);
        expect($ackJpy->status)->toBe(GenerationStatus::Queued)
            ->and($ackJpy->price)->toBeNull()
            ->and($ackJpy->priceEvidenceRejected)->toBeTrue()
            ->and($ackJpy->priceObservation)->toBe([
                'stage' => 'submit_ack',
                'settled' => false,
                'rejected' => true,
                'rejection_reason' => 'unsupported_currency',
                'amount_micros' => null,
            ]);

        $ackBad = $providerDriver->submit($record, $modelDriver, ['prompt' => 'A cat']);
        expect($ackBad->status)->toBe(GenerationStatus::Queued)
            ->and($ackBad->price)->toBeNull()
            ->and($ackBad->priceEvidenceRejected)->toBeTrue()
            ->and($ackBad->priceObservation)->toBe([
                'stage' => 'submit_ack',
                'settled' => false,
                'rejected' => true,
                'rejection_reason' => 'malformed_cost',
                'amount_micros' => null,
            ]);
    });

    it('captures unsettled observation on BFL explicit 4xx without leaking into ErrorNormalizer and omits on 408 or 5xx', function (): void {
        config()->set('services.black_forest_labs.api_key', 'test-bfl-key');
        config()->set('services.black_forest_labs.base_url', 'https://api.bfl.ai/v1');

        Http::fake([
            'api.bfl.ai/*' => Http::sequence()
                ->push(['error' => 'bad request', 'cost' => 2.5], 400)
                ->push(['error' => 'bad currency', 'cost' => 2.5, 'currency' => 'JPY'], 422)
                ->push(['error' => 'timeout', 'cost' => 2.5], 408)
                ->push(['error' => 'server error', 'cost' => 2.5, 'currency' => 'JPY'], 500),
        ]);

        $providerDriver = app(BlackForestLabsProviderDriver::class);
        $modelDriver = app(Flux2Max::class);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->request_payload = ['prompt' => 'A cat'];

        try {
            $providerDriver->submit($record, $modelDriver, ['prompt' => 'A cat']);
            test()->fail('Expected ProviderResponseException for 400');
        } catch (ProviderResponseException $e) {
            expect($e->statusCode)->toBe(400)
                ->and($e->priceEvidenceRejected)->toBeFalse()
                ->and($e->priceObservation)->toBe([
                    'stage' => 'submit_4xx',
                    'settled' => false,
                    'rejected' => false,
                    'rejection_reason' => null,
                    'amount_micros' => 25_000,
                ]);
            $normalized = ErrorNormalizer::fromException($e);
            expect($normalized->meta)->not->toHaveKey('priceObservation')
                ->and($normalized->meta)->not->toHaveKey('priceEvidenceRejected');
        }

        try {
            $providerDriver->submit($record, $modelDriver, ['prompt' => 'A cat']);
            test()->fail('Expected ProviderResponseException for 422');
        } catch (ProviderResponseException $e) {
            expect($e->statusCode)->toBe(422)
                ->and($e->priceEvidenceRejected)->toBeTrue()
                ->and($e->priceObservation['rejected'] ?? null)->toBeTrue()
                ->and($e->priceObservation['rejection_reason'] ?? null)->toBe('unsupported_currency');
        }

        foreach ([408, 500] as $expectedStatus) {
            try {
                $providerDriver->submit($record, $modelDriver, ['prompt' => 'A cat']);
                test()->fail('Expected ProviderResponseException for '.$expectedStatus);
            } catch (ProviderResponseException $e) {
                expect($e->statusCode)->toBe($expectedStatus)
                    ->and($e->priceEvidenceRejected)->toBeFalse()
                    ->and($e->priceObservation)->toBeNull();
            }
        }
    });

    it('returns null from getPrice and interpretLifecyclePayload on Ready with rejected price evidence instead of catalog fallback', function (): void {
        $modelDriver = app(Flux2Max::class);
        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->request_payload = ['prompt' => 'A cat', 'width' => 1024, 'height' => 1024];

        $response = new ImageGenerationResponseData(
            model: 'black-forest-labs/flux/flux-2-max',
            provider: 'black-forest-labs',
            prompt: 'A cat',
            images: [
                new GeneratedImageData(
                    providerAssetId: null,
                    mimeType: 'image/png',
                    binaryPayload: null,
                    sourceUrl: 'https://delivery.bfl.ai/sample.png',
                    format: 'png',
                ),
            ],
            format: 'png',
        );

        foreach ([['cost' => 3.0, 'currency' => 'JPY'], ['cost' => 'bad'], ['cost' => -1], ['cost' => true]] as $rejectedPayload) {
            expect($modelDriver->getPrice($record, $response, $rejectedPayload))->toBeNull();

            $lifecycle = $modelDriver->interpretLifecyclePayload(array_merge([
                'id' => 'bfl-ready-rejected',
                'status' => 'Ready',
                'result' => ['sample' => 'https://delivery.bfl.ai/sample.png'],
            ], $rejectedPayload), $record);

            expect($lifecycle->status)->toBe(GenerationStatus::Succeeded)
                ->and($lifecycle->price)->toBeNull()
                ->and($lifecycle->priceEvidenceRejected)->toBeTrue()
                ->and($lifecycle->priceObservation['rejected'] ?? null)->toBeTrue();
        }
    });

    it('rejects overflow and unrepresentable explicit provider costs before integer casting while preserving valid micro boundaries', function (): void {
        $modelDriver = app(Flux2Max::class);
        $record = new ImageGenerationRequestRecord;
        $record->model = 'black-forest-labs/flux/flux-2-max';
        $record->request_payload = ['prompt' => 'A cat', 'width' => 1024, 'height' => 1024];

        $response = new ImageGenerationResponseData(
            model: 'black-forest-labs/flux/flux-2-max',
            provider: 'black-forest-labs',
            prompt: 'A cat',
            images: [
                new GeneratedImageData(
                    providerAssetId: null,
                    mimeType: 'image/png',
                    binaryPayload: null,
                    sourceUrl: 'https://delivery.bfl.ai/sample.png',
                    format: 'png',
                ),
            ],
            format: 'png',
        );

        foreach ([0, 0.0, '0'] as $zeroCost) {
            $zeroPrice = $modelDriver->extractExplicitProviderPrice(['cost' => $zeroCost, 'currency' => 'USD']);
            expect($zeroPrice)->not->toBeNull()
                ->and($zeroPrice->amountMicros)->toBe(0)
                ->and($zeroPrice->currency)->toBe('USD')
                ->and($zeroPrice->source)->toBe('provider')
                ->and($modelDriver->hasRejectedProviderPriceEvidence(['cost' => $zeroCost, 'currency' => 'USD']))->toBeFalse()
                ->and($modelDriver->extractPriceObservation(['cost' => $zeroCost, 'currency' => 'USD'], 'terminal_failed', true))->toBe([
                    'stage' => 'terminal_failed',
                    'settled' => true,
                    'rejected' => false,
                    'rejection_reason' => null,
                    'amount_micros' => 0,
                ]);
        }

        $ordinaryPrice = $modelDriver->extractExplicitProviderPrice(['cost' => 4.5, 'currency' => 'USD']);
        expect($ordinaryPrice)->not->toBeNull()
            ->and($ordinaryPrice->amountMicros)->toBe(45_000)
            ->and($ordinaryPrice->toDecimalString())->toBe('0.045000')
            ->and($ordinaryPrice->source)->toBe('provider');

        $maxBoundaryPrice = $modelDriver->extractExplicitProviderPrice(['cost' => '922337203685477.5807', 'currency' => 'USD']);
        expect($maxBoundaryPrice)->not->toBeNull()
            ->and($maxBoundaryPrice->amountMicros)->toBe(PHP_INT_MAX)
            ->and($maxBoundaryPrice->source)->toBe('provider');

        $invalidCosts = [
            1e308,
            '1e308',
            '922337203685477.5808',
            '922337203685477.58075',
            '1e999999',
            -1,
            '-0.01',
            true,
            false,
            'bad',
            [],
            NAN,
            INF,
            -INF,
        ];

        foreach ($invalidCosts as $invalidCost) {
            $payload = ['cost' => $invalidCost, 'currency' => 'USD'];

            expect($modelDriver->extractExplicitProviderPrice($payload))->toBeNull()
                ->and($modelDriver->hasRejectedProviderPriceEvidence($payload))->toBeTrue()
                ->and($modelDriver->getPrice($record, $response, $payload))->toBeNull();

            $observation = $modelDriver->extractPriceObservation($payload, 'terminal_succeeded', true);
            expect($observation)->not->toBeNull()
                ->and($observation['settled'])->toBeFalse()
                ->and($observation['rejected'])->toBeTrue()
                ->and($observation['rejection_reason'])->toBe('malformed_cost')
                ->and($observation['amount_micros'])->toBeNull();

            $readyLifecycle = $modelDriver->interpretLifecyclePayload([
                'id' => 'bfl-ready-overflow',
                'status' => 'Ready',
                'cost' => $invalidCost,
                'currency' => 'USD',
                'result' => ['sample' => 'https://delivery.bfl.ai/sample.png'],
            ], $record);

            expect($readyLifecycle->status)->toBe(GenerationStatus::Succeeded)
                ->and($readyLifecycle->price)->toBeNull()
                ->and($readyLifecycle->priceEvidenceRejected)->toBeTrue()
                ->and($readyLifecycle->priceObservation['rejected'] ?? null)->toBeTrue();

            $failedLifecycle = $modelDriver->interpretLifecyclePayload([
                'id' => 'bfl-failed-overflow',
                'status' => 'Failed',
                'cost' => $invalidCost,
                'currency' => 'USD',
                'error' => 'upstream failed',
            ], $record);

            expect($failedLifecycle->status)->toBe(GenerationStatus::Failed)
                ->and($failedLifecycle->price)->toBeNull()
                ->and($failedLifecycle->providerConfirmedFailure)->toBeTrue()
                ->and($failedLifecycle->priceEvidenceRejected)->toBeTrue()
                ->and($failedLifecycle->priceObservation['rejected'] ?? null)->toBeTrue();
        }
    });
});
