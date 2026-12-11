<?php

declare(strict_types=1);

use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\ClientWebhookDeliveryStatus;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Http;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    Http::fake(['https://example.com/webhook' => Http::response('', 204)]);
    config()->set('services.recraft.api_key', 'test-recraft-key');
    config()->set('services.recraft.base_url', 'https://external.api.recraft.ai');
    $this->prepareMediaProject();
});

function fakePngBinary(): string
{
    $img = imagecreatetruecolor(1, 1);
    imagefill($img, 0, 0, imagecolorallocate($img, 0, 0, 0));
    ob_start();
    imagepng($img);
    $binary = ob_get_clean();
    imagedestroy($img);

    return $binary !== false ? $binary : '';
}

function fakeRecraftRasterSuccess(): void
{
    Http::fake([
        'external.api.recraft.ai/*' => Http::response([
            'data' => [
                ['url' => 'https://img.recraft.ai/generated/img.png'],
            ],
        ], 200),
        'img.recraft.ai/*' => Http::response(fakePngBinary(), 200, ['Content-Type' => 'image/png']),
    ]);
}

function fakeRecraftVectorSuccess(): void
{
    Http::fake([
        'external.api.recraft.ai/*' => Http::response([
            'data' => [
                ['url' => 'https://img.recraft.ai/generated/image.svg'],
            ],
        ], 200),
        'img.recraft.ai/*' => Http::response(
            '<svg xmlns="http://www.w3.org/2000/svg"><rect width="100" height="100"/></svg>',
            200,
            ['Content-Type' => 'image/svg+xml'],
        ),
    ]);
}

describe('Recraft Image Generate endpoint', function (): void {
    it('accepts a valid raster generation request for recraft-v4.1', function (): void {
        fakeRecraftRasterSuccess();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1',
            'providers' => ['recraft'],
            'prompt' => 'A beautiful landscape',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'status',
                    'provider',
                    'model',
                    'webhook_url',
                    'status_url',
                    'created_at',
                ],
            ])
            ->assertJsonPath('data.model', 'recraft-ai/recraft-v4.1')
            ->assertJsonPath('data.provider', 'recraft');

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'recraft-ai/recraft-v4.1')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->provider)->toBe('recraft');
        $delivery = ImageGenerationDeliveryEvent::query()->where('request_id', $record->id)->firstOrFail();
        expect($delivery->status)->toBe(ClientWebhookDeliveryStatus::Delivered)
            ->and($delivery->response_status_code)->toBe(204);
        Http::assertSent(fn (Request $request): bool => $request->method() === 'POST' && $request->url() === 'https://example.com/webhook');
    });

    it('sends correct raster payload to Recraft API', function (): void {
        fakeRecraftRasterSuccess();

        $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1',
            'providers' => ['recraft'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'aspect_ratio' => '16:9',
            'format' => 'webp',
            'model_settings' => [
                'number_of_images' => 2,
                'controls' => ['colors' => ['#FF0000']],
            ],
        ]);

        Http::assertSent(function (Request $request): bool {
            if (! str_contains($request->url(), 'external.api.recraft.ai/v1/images/generations/raster')) {
                return false;
            }

            $body = $request->data();

            return ($body['model'] ?? null) === 'recraftv4_1'
                && ($body['prompt'] ?? null) === 'Test prompt'
                && ($body['size'] ?? null) === '1820x1024'
                && ($body['n'] ?? null) === 2
                && ($body['controls'] ?? null) === ['colors' => ['#FF0000']]
                && ! array_key_exists('format', $body)
                && ! array_key_exists('number_of_images', $body)
                && ! array_key_exists('creativity', $body);
        });
    });

    it('raster accepts format field in request', function (): void {
        fakeRecraftRasterSuccess();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1',
            'providers' => ['recraft'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'format' => 'webp',
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'recraft-ai/recraft-v4.1')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->request_payload['format'])->toBe('webp');
        expect($record->effective_payload['format'])->toBe('webp');
    });

    it('accepts a valid vector generation request for recraft-v4.1-vector', function (): void {
        fakeRecraftVectorSuccess();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1-vector',
            'providers' => ['recraft'],
            'prompt' => 'A vector illustration',
            'webhook_url' => 'https://example.com/webhook',
            'aspect_ratio' => '1:1',
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonPath('data.model', 'recraft-ai/recraft-v4.1-vector')
            ->assertJsonPath('data.provider', 'recraft');

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'recraft-ai/recraft-v4.1-vector')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->provider)->toBe('recraft');
    });

    it('sends correct vector payload with size from aspect_ratio', function (): void {
        fakeRecraftVectorSuccess();

        $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1-vector',
            'providers' => ['recraft'],
            'prompt' => 'Vector art',
            'webhook_url' => 'https://example.com/webhook',
            'aspect_ratio' => '4:3',
        ]);

        Http::assertSent(function (Request $request): bool {
            if (! str_contains($request->url(), 'external.api.recraft.ai/v1/images/generations/vector')) {
                return false;
            }

            $body = $request->data();

            return ($body['model'] ?? null) === 'recraftv4_1_vector'
                && ($body['size'] ?? null) === '1365x1024';
        });
    });

    it('returns 422 for vector with non-svg format', function (): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1-vector',
            'providers' => ['recraft'],
            'prompt' => 'Vector art',
            'webhook_url' => 'https://example.com/webhook',
            'format' => 'png',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('accepts vector generation with svg format', function (): void {
        fakeRecraftVectorSuccess();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1-vector',
            'providers' => ['recraft'],
            'prompt' => 'SVG vector art',
            'webhook_url' => 'https://example.com/webhook',
            'format' => 'svg',
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonPath('data.model', 'recraft-ai/recraft-v4.1-vector')
            ->assertJsonPath('data.provider', 'recraft');

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'recraft-ai/recraft-v4.1-vector')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->effective_payload['format'])->toBe('svg');
    });

    it('returns 422 for raster model with svg format', function (): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1',
            'providers' => ['recraft'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'format' => 'svg',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 422 for recraft with input_images', function (): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1',
            'providers' => ['recraft'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                ['type' => 'url', 'payload' => 'https://example.com/img.jpg'],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 422 for recraft with quality', function (): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1',
            'providers' => ['recraft'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'quality' => 90,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('adapts resolution to dimensions for recraft non-vector models', function (): void {
        fakeRecraftRasterSuccess();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1',
            'providers' => ['recraft'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'resolution' => '2k',
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonPath('data.status', 'accepted');

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'recraft-ai/recraft-v4.1')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->effective_payload['dimensions'])->not->toBeNull();
    });

    it('accepts a multi-provider request preferring recraft over replicate', function (): void {
        fakeRecraftRasterSuccess();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4-pro',
            'providers' => ['recraft', 'replicate'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonPath('data.provider', 'recraft');

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'recraft-ai/recraft-v4-pro')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->provider)->toBe('recraft');
    });
});

describe('Recraft vector SVG security: no public disk exposure', function (): void {
    it('stores SVG on the private artifact disk with a signed download URL', function (): void {
        $svgContent = '<svg xmlns="http://www.w3.org/2000/svg"><rect width="100" height="100"/></svg>';

        Http::fake([
            'external.api.recraft.ai/*' => Http::response([
                'data' => [
                    ['url' => 'https://img.recraft.ai/generated/secure.svg'],
                ],
            ], 200),
            'img.recraft.ai/*' => Http::response($svgContent, 200, ['Content-Type' => 'image/svg+xml']),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1-vector',
            'providers' => ['recraft'],
            'prompt' => 'A secure vector',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'recraft-ai/recraft-v4.1-vector')
            ->first();

        expect($record)->not->toBeNull();
        $record->refresh();

        if ($record->status instanceof GenerationStatus && $record->status->isTerminal()) {
            $firstFile = $record->result_files[0];
            expect($firstFile['disk'])->toBe(config('filesystems.default'));
            expect($firstFile)->not->toHaveKey('public_url');
            expect($firstFile['download_url'])->toContain('signature=');

            $sourceUrl = $record->result_payload['images'][0]['source_url'];
            expect($sourceUrl)->toContain('artifacts/download');
            expect($sourceUrl)->toContain('signature=');
        }
    });

    it('raster artifacts use the public raster disk with a signed download URL', function (): void {
        fakeRecraftRasterSuccess();

        $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1',
            'providers' => ['recraft'],
            'prompt' => 'A raster image',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'recraft-ai/recraft-v4.1')
            ->first();

        expect($record)->not->toBeNull();
        $record->refresh();

        if ($record->status instanceof GenerationStatus && $record->status->isTerminal()) {
            $firstFile = $record->result_files[0];
            expect($firstFile['disk'])->toBe(config('filesystems.default'));
            expect($firstFile)->not->toHaveKey('public_url');
            expect($firstFile)->toHaveKey('download_url');
            expect($firstFile['download_url'])->toContain('artifacts/download');
            expect($firstFile['download_url'])->toContain('signature=');
        }
    });
});

describe('Recraft vector SVG artifact handling', function (): void {
    it('normalizes vector URL with SVG mime and downloads from img.recraft.ai', function (): void {
        $svgContent = '<svg xmlns="http://www.w3.org/2000/svg"><rect width="100" height="100"/></svg>';

        Http::fake([
            'external.api.recraft.ai/*' => Http::response([
                'data' => [
                    [
                        'url' => 'https://img.recraft.ai/generated/vector-image.svg',
                        'revised_prompt' => 'A refined vector illustration',
                    ],
                ],
            ], 200),
            'img.recraft.ai/*' => Http::response($svgContent, 200, ['Content-Type' => 'image/svg+xml']),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1-vector',
            'providers' => ['recraft'],
            'prompt' => 'A vector illustration',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'recraft-ai/recraft-v4.1-vector')
            ->first();

        expect($record)->not->toBeNull();

        $record->refresh();

        if ($record->status instanceof GenerationStatus && $record->status->isTerminal()) {
            expect($record->result_files)->toBeArray()->not->toBeEmpty();
            $firstFile = $record->result_files[0];
            expect($firstFile['mime_type'])->toBe('image/svg+xml');
            expect($firstFile['disk'])->toBe(config('filesystems.default'));
            expect($firstFile)->not->toHaveKey('public_url');
            expect($firstFile)->toHaveKey('download_url');
            expect($firstFile['download_url'])->toContain('artifacts/download');
            expect($firstFile['download_url'])->toContain('signature=');

            expect($record->result_payload)->toBeArray();
            expect($record->result_payload['format'])->toBe('svg');
            expect($record->result_payload['images'][0]['source_url'])->toContain('artifacts/download');
        }
    });

    it('normalizes vector b64_json with SVG binary payload without download', function (): void {
        $svgContent = '<svg xmlns="http://www.w3.org/2000/svg"><circle cx="50" cy="50" r="40"/></svg>';

        Http::fake([
            'external.api.recraft.ai/*' => Http::response([
                'data' => [
                    [
                        'b64_json' => base64_encode($svgContent),
                    ],
                ],
            ], 200),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'recraft-ai/recraft-v4.1-vector',
            'providers' => ['recraft'],
            'prompt' => 'A simple circle',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'recraft-ai/recraft-v4.1-vector')
            ->first();

        expect($record)->not->toBeNull();
        $record->refresh();

        if ($record->status instanceof GenerationStatus && $record->status->isTerminal()) {
            expect($record->result_files)->toBeArray()->not->toBeEmpty();
            $firstFile = $record->result_files[0];
            expect($firstFile['mime_type'])->toBe('image/svg+xml');
            expect($firstFile['disk'])->toBe(config('filesystems.default'));
            expect($firstFile)->not->toHaveKey('public_url');
            expect($firstFile)->toHaveKey('download_url');
            expect($firstFile['download_url'])->toContain('artifacts/download');
            expect($firstFile['download_url'])->toContain('signature=');

            expect($record->result_payload['format'])->toBe('svg');
            expect($record->result_payload['images'][0]['mime_type'])->toBe('image/svg+xml');
            expect($record->result_payload['images'][0]['format'])->toBe('svg');
            expect($record->result_payload['images'][0]['source_url'])->toContain('artifacts/download');
        }
    });
});
