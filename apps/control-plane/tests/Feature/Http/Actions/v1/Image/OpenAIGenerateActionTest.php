<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Config;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Str;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    Http::fake();
    Config::set('services.openai.api_key', 'test-openai-key');
    $this->prepareMediaProject();
});

describe('OpenAI direct generation', function (): void {
    it('generates image via direct OpenAI generations endpoint', function (): void {
        $fakeB64 = base64_encode('openai-generated-image');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([
                'created' => time(),
                'data' => [
                    ['b64_json' => $fakeB64],
                ],
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-2',
            'providers' => ['openai'],
            'prompt' => 'A photo of a cat wearing sunglasses',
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
            ->assertJsonPath('data.model', 'openai/gpt-image-2')
            ->assertJsonPath('data.provider', 'openai');
    });

    it('generates image via direct OpenAI with gpt-image-1.5', function (): void {
        $fakeB64 = base64_encode('openai-15-image');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([
                'created' => time(),
                'data' => [
                    ['b64_json' => $fakeB64],
                ],
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-1.5',
            'providers' => ['openai'],
            'prompt' => 'A watercolor painting of a robot',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonPath('data.model', 'openai/gpt-image-1.5')
            ->assertJsonPath('data.provider', 'openai');
    });

    it('maps aspect_ratio to size parameter for gpt-image-2', function (): void {
        $fakeB64 = base64_encode('openai-sized-image');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([
                'created' => time(),
                'data' => [
                    ['b64_json' => $fakeB64],
                ],
            ], 200),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-2',
            'providers' => ['openai'],
            'prompt' => 'A landscape photo',
            'webhook_url' => 'https://example.com/webhook',
            'aspect_ratio' => '3:2',
        ])->assertStatus(202);

        Http::assertSent(function (Request $request): bool {
            return $request->url() === 'https://api.openai.com/v1/images/generations'
                && ($request['size'] ?? null) === '1536x1024'
                && ! isset($request['aspect_ratio'])
                && ! isset($request['response_format']);
        });
    });

    it('maps aspect_ratio 2:3 to portrait size', function (): void {
        $fakeB64 = base64_encode('openai-portrait-image');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([
                'created' => time(),
                'data' => [
                    ['b64_json' => $fakeB64],
                ],
            ], 200),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-2',
            'providers' => ['openai'],
            'prompt' => 'A portrait photo',
            'webhook_url' => 'https://example.com/webhook',
            'aspect_ratio' => '2:3',
        ])->assertStatus(202);

        Http::assertSent(function (Request $request): bool {
            return $request->url() === 'https://api.openai.com/v1/images/generations'
                && ($request['size'] ?? null) === '1024x1536';
        });
    });

    it('passes model settings to OpenAI payload', function (): void {
        $fakeB64 = base64_encode('openai-settings-image');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([
                'created' => time(),
                'data' => [
                    ['b64_json' => $fakeB64],
                ],
            ], 200),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-2',
            'providers' => ['openai'],
            'prompt' => 'Test settings',
            'webhook_url' => 'https://example.com/webhook',
            'model_settings' => [
                'quality_mode' => 'high',
                'background' => 'opaque',
                'number_of_images' => 2,
            ],
        ])->assertStatus(202);

        Http::assertSent(function (Request $request): bool {
            return $request->url() === 'https://api.openai.com/v1/images/generations'
                && ($request['quality'] ?? null) === 'high'
                && ($request['background'] ?? null) === 'opaque'
                && ($request['n'] ?? null) === 2
                && ! isset($request['response_format']);
        });
    });
});

describe('OpenAI direct edit', function (): void {
    it('sends edit request with input images via images array', function (): void {
        $img = imagecreatetruecolor(1, 1);
        imagefill($img, 0, 0, imagecolorallocate($img, 0, 0, 0));
        ob_start();
        imagepng($img);
        $pngBinary = ob_get_clean();
        imagedestroy($img);
        $base64 = base64_encode($pngBinary);

        $fakeB64 = base64_encode('openai-edited-image');

        Http::fake([
            'api.openai.com/v1/images/edits' => Http::response([
                'created' => time(),
                'data' => [
                    ['b64_json' => $fakeB64],
                ],
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-2',
            'providers' => ['openai'],
            'prompt' => 'Add watercolor effect',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                [
                    'type' => 'base64',
                    'payload' => $base64,
                    'reference' => 'source',
                    'mime_type' => 'image/png',
                ],
            ],
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonPath('data.model', 'openai/gpt-image-2');

        Http::assertSent(function (Request $request): bool {
            if ($request->url() !== 'https://api.openai.com/v1/images/edits') {
                return false;
            }

            $body = $request->data();

            if (! isset($body['images']) || ! is_array($body['images']) || count($body['images']) !== 1) {
                return false;
            }

            if (! isset($body['images'][0]['image_url']) || ! is_string($body['images'][0]['image_url'])) {
                return false;
            }

            return str_starts_with($body['images'][0]['image_url'], 'data:image/png;base64,')
                && ($body['prompt'] ?? null) === 'Add watercolor effect'
                && ($body['model'] ?? null) === 'gpt-image-2';
        });
    });

    it('sends multiple input images in images array when editing', function (): void {
        $img1 = imagecreatetruecolor(1, 1);
        imagefill($img1, 0, 0, imagecolorallocate($img1, 255, 0, 0));
        ob_start();
        imagepng($img1);
        $bin1 = ob_get_clean();
        imagedestroy($img1);
        $b64_1 = base64_encode($bin1);

        $img2 = imagecreatetruecolor(1, 1);
        imagefill($img2, 0, 0, imagecolorallocate($img2, 0, 255, 0));
        ob_start();
        imagepng($img2);
        $bin2 = ob_get_clean();
        imagedestroy($img2);
        $b64_2 = base64_encode($bin2);

        $fakeB64 = base64_encode('openai-edited-multi');

        Http::fake([
            'api.openai.com/v1/images/edits' => Http::response([
                'created' => time(),
                'data' => [
                    ['b64_json' => $fakeB64],
                ],
            ], 200),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-2',
            'providers' => ['openai'],
            'prompt' => 'Blend two styles',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                [
                    'type' => 'base64',
                    'payload' => $b64_1,
                    'reference' => 'ref1',
                    'mime_type' => 'image/png',
                ],
                [
                    'type' => 'base64',
                    'payload' => $b64_2,
                    'reference' => 'ref2',
                    'mime_type' => 'image/png',
                ],
            ],
        ])->assertStatus(202);

        Http::assertSent(function (Request $request): bool {
            return $request->url() === 'https://api.openai.com/v1/images/edits'
                && isset($request['images'])
                && is_array($request['images'])
                && count($request['images']) === 2;
        });
    });
});

describe('OpenAI payload field compliance', function (): void {
    it('omits response_format from generation payload', function (): void {
        $fakeB64 = base64_encode('openai-response-format-test');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([
                'created' => time(),
                'data' => [
                    ['b64_json' => $fakeB64],
                ],
            ], 200),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-2',
            'providers' => ['openai'],
            'prompt' => 'Test response_format',
            'webhook_url' => 'https://example.com/webhook',
        ])->assertStatus(202);

        Http::assertSent(function (Request $request): bool {
            return $request->url() === 'https://api.openai.com/v1/images/generations'
                && ! isset($request['response_format']);
        });
    });

    it('omits output_compression when format is png', function (): void {
        $fakeB64 = base64_encode('openai-png-test');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([
                'created' => time(),
                'data' => [
                    ['b64_json' => $fakeB64],
                ],
            ], 200),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-2',
            'providers' => ['openai'],
            'prompt' => 'Test png format',
            'webhook_url' => 'https://example.com/webhook',
            'format' => 'png',
        ])->assertStatus(202);

        Http::assertSent(function (Request $request): bool {
            return $request->url() === 'https://api.openai.com/v1/images/generations'
                && ($request['output_format'] ?? null) === 'png'
                && ! isset($request['output_compression'])
                && ! isset($request['response_format']);
        });
    });

    it('sends output_compression for jpeg format', function (): void {
        $fakeB64 = base64_encode('openai-jpeg-test');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([
                'created' => time(),
                'data' => [
                    ['b64_json' => $fakeB64],
                ],
            ], 200),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-2',
            'providers' => ['openai'],
            'prompt' => 'Test jpeg format',
            'webhook_url' => 'https://example.com/webhook',
            'format' => 'jpeg',
        ])->assertStatus(202);

        Http::assertSent(function (Request $request): bool {
            return $request->url() === 'https://api.openai.com/v1/images/generations'
                && ($request['output_format'] ?? null) === 'jpeg'
                && isset($request['output_compression']);
        });
    });

    it('sends output_compression for webp format', function (): void {
        $fakeB64 = base64_encode('openai-webp-test');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([
                'created' => time(),
                'data' => [
                    ['b64_json' => $fakeB64],
                ],
            ], 200),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-2',
            'providers' => ['openai'],
            'prompt' => 'Test webp format',
            'webhook_url' => 'https://example.com/webhook',
            'format' => 'webp',
        ])->assertStatus(202);

        Http::assertSent(function (Request $request): bool {
            return $request->url() === 'https://api.openai.com/v1/images/generations'
                && ($request['output_format'] ?? null) === 'webp'
                && isset($request['output_compression']);
        });
    });
});

describe('OpenAI canonical alias coexistence with Replicate', function (): void {
    it('routes openai/gpt-image-2 to Replicate when providers restricts to replicate', function (): void {
        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'starting',
                'version' => 'openai/gpt-image-2',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-2',
            'providers' => ['replicate'],
            'prompt' => 'Test canonical routing',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonPath('data.model', 'openai/gpt-image-2')
            ->assertJsonPath('data.provider', 'replicate');

        Http::assertSent(function (Request $request): bool {
            return str_ends_with($request->url(), '/predictions');
        });
    });

    it('routes openai/gpt-image-2 to OpenAI when providers restricts to openai', function (): void {
        $fakeB64 = base64_encode('openai-routed');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([
                'created' => time(),
                'data' => [
                    ['b64_json' => $fakeB64],
                ],
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-2',
            'providers' => ['openai'],
            'prompt' => 'Test openai routing',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonPath('data.model', 'openai/gpt-image-2')
            ->assertJsonPath('data.provider', 'openai');

        Http::assertSent(function (Request $request): bool {
            return $request->url() === 'https://api.openai.com/v1/images/generations';
        });
    });

    it('routes openai/gpt-image-1.5 to Replicate when providers restricts to replicate', function (): void {
        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'starting',
                'version' => 'openai/gpt-image-1.5',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-1.5',
            'providers' => ['replicate'],
            'prompt' => 'Test canonical routing 1.5',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonPath('data.model', 'openai/gpt-image-1.5')
            ->assertJsonPath('data.provider', 'replicate');
    });

    it('routes openai/gpt-image-1.5 to OpenAI when providers restricts to openai', function (): void {
        $fakeB64 = base64_encode('openai-15-routed');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([
                'created' => time(),
                'data' => [
                    ['b64_json' => $fakeB64],
                ],
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-1.5',
            'providers' => ['openai'],
            'prompt' => 'Test openai 1.5 routing',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonPath('data.model', 'openai/gpt-image-1.5')
            ->assertJsonPath('data.provider', 'openai');
    });
});

describe('OpenAI error and edge cases', function (): void {
    it('accepts resolution and maps to quality_mode for gpt-image-2', function (): void {
        $fakeB64 = base64_encode('openai-resolution-test');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([
                'created' => time(),
                'data' => [
                    ['b64_json' => $fakeB64],
                ],
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-2',
            'providers' => ['openai'],
            'prompt' => 'Test resolution',
            'webhook_url' => 'https://example.com/webhook',
            'resolution' => '2k',
        ]);

        $response->assertStatus(202);

        Http::assertSent(function (Request $request): bool {
            return ($request['quality'] ?? null) === 'medium'
                && ($request['model'] ?? null) === 'gpt-image-2'
                && ! isset($request['resolution']);
        });
    });

    it('rejects explicit dimensions for GPT models', function (): void {
        Http::fake([
            'api.openai.com/*' => Http::response([
                'created' => time(),
                'data' => [['b64_json' => base64_encode('openai-dimensions')]],
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-2',
            'providers' => ['openai'],
            'prompt' => 'Test dimensions',
            'webhook_url' => 'https://example.com/webhook',
            'dimensions' => ['width' => 1024, 'height' => 1024],
        ]);

        $response
            ->assertStatus(422);
    });

    it('records ImageGenerationRequestRecord for successful OpenAI generation', function (): void {
        $fakeB64 = base64_encode('openai-record');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([
                'created' => time(),
                'data' => [
                    ['b64_json' => $fakeB64],
                ],
            ], 200),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-2',
            'providers' => ['openai'],
            'prompt' => 'Record this generation',
            'webhook_url' => 'https://example.com/webhook',
        ])->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'openai/gpt-image-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->provider)->toBe('openai');
        expect($record->status)->toBeInstanceOf(GenerationStatus::class);
    });
});
