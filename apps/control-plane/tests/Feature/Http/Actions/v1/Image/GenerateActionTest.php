<?php

declare(strict_types=1);

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaBillingAggregate;
use App\Models\User;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Helpers\DnsPinner;
use GuzzleHttp\Psr7\Response;
use Illuminate\Contracts\Filesystem\Filesystem;
use Illuminate\Http\Client\Factory;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\Bus;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Tests\Support\InteractsWithMediaTenancy;

function validPngBinary(): string
{
    return pack('H*', '89504E470D0A1A0A0000000D4948445200000001000000010802000000907753DE0000000C4944415408D76360F8CF000000020141018B36892B0000000049454E44AE426082');
}

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    Http::fake();
    Storage::fake('local');
    $this->user = User::factory()->create();
    $this->prepareMediaProject($this->user);
});

it('rejects missing and private webhook targets before dispatch', function (): void {
    $this->postJson('/api/v1/images/generations', [
        'model' => 'google/nano-banana-2',
        'prompt' => 'A test prompt',
    ])->assertUnprocessable();

    $this->postJson('/api/v1/images/generations', [
        'model' => 'google/nano-banana-2',
        'prompt' => 'A test prompt',
        'webhook_url' => 'http://localhost/hook',
    ])->assertUnprocessable();

    expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
});

it('rejects malformed image source shapes, URLs, upload IDs, and base64 MIME declarations', function (): void {
    $response = $this->postJson('/api/v1/images/generations', [
        'model' => 'google/nano-banana-2',
        'prompt' => 'A test prompt',
        'webhook_url' => 'https://example.com/hook',
        'input_image' => ['type' => 'url', 'payload' => 'ftp://example.com/input.png'],
        'input_images' => [
            'invalid-shape',
            ['type' => 'url', 'payload' => 'not-a-url'],
            ['type' => 'url', 'payload' => 'ftp://example.com/input.png'],
            ['type' => 'url', 'payload' => 'http://127.0.0.1/input.png'],
            ['type' => 'upload_id', 'payload' => ''],
            ['type' => 'base64', 'payload' => '***'],
            ['type' => 'base64', 'payload' => base64_encode('not an image')],
            ['type' => 'base64', 'payload' => validPngBase64(), 'mime_type' => 'image/jpeg'],
            ['type' => 'base64', 'payload' => 'data:image/png;base64,'.validPngBase64()],
        ],
        'mask_image' => ['type' => 'url', 'payload' => 'ftp://example.com/mask.png'],
        'objects_image' => ['type' => 'upload_id', 'payload' => ''],
    ]);

    $response->assertUnprocessable();
    expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
});

it('rejects a non-object singular image source', function (): void {
    $this->postJson('/api/v1/images/generations', [
        'model' => 'google/nano-banana-2',
        'prompt' => 'A test prompt',
        'webhook_url' => 'https://example.com/hook',
        'input_image' => 'not-an-object',
    ])->assertUnprocessable();
});

describe('Image Generate endpoint', function (): void {
    it('accepts and processes a valid generation request', function (): void {
        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'starting',
                'version' => 'google/nano-banana-2',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['replicate'],
            'prompt' => 'A beautiful sunset over the mountains',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'status',
                    'provider',
                    'initial_provider',
                    'routed',
                    'model',
                    'webhook_url',
                    'status_url',
                    'created_at',
                ],
            ])
            ->assertJsonPath('data.model', 'google/nano-banana-2')
            ->assertJsonPath('data.provider', 'replicate')
            ->assertJsonPath('data.initial_provider', 'replicate')
            ->assertJsonPath('data.routed', false)
            ->assertJsonPath('data.billing.observation_unit', 'generation')
            ->assertJsonPath('data.billing.provenance', 'unknown')
            ->assertJsonPath('data.billing.currency', 'XXX')
            ->assertJsonPath('data.billing.currency_kind', 'non_currency_unknown_bucket');

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'google/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->status)->toBeInstanceOf(GenerationStatus::class);
        expect($record->provider)->toBe('replicate');
        expect($record->initial_provider)->toBe('replicate');
        expect($record->routed)->toBeFalse();
    });

    it('clamps webp to jpg in upstream Replicate payload for Nano Banana 2', function (): void {
        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'starting',
                'version' => 'google/nano-banana-2',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'providers' => ['replicate'],
            'prompt' => 'A beautiful sunset over the mountains',
            'webhook_url' => 'https://example.com/webhook',
            'format' => 'webp',
        ]);

        $response->assertStatus(202);

        Http::assertSent(function (Request $request): bool {
            return str_ends_with($request->url(), '/predictions')
                && ($request['input']['output_format'] ?? null) === 'jpg';
        });

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'google/nano-banana-2')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->request_payload['format'])->toBe('webp');
        expect($record->effective_payload['format'])->toBe('webp');
    });

    it('clamps webp to jpg in upstream Replicate payload for Nano Banana Pro', function (): void {
        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'starting',
                'version' => 'google/nano-banana-pro',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-pro',
            'providers' => ['replicate'],
            'prompt' => 'A beautiful sunset over the mountains',
            'webhook_url' => 'https://example.com/webhook',
            'format' => 'webp',
        ]);

        $response->assertStatus(202);

        Http::assertSent(function (Request $request): bool {
            return str_ends_with($request->url(), '/predictions')
                && ($request['input']['output_format'] ?? null) === 'jpg';
        });

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'google/nano-banana-pro')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->request_payload['format'])->toBe('webp');
        expect($record->effective_payload['format'])->toBe('webp');
    });

    it('accepts a request with all optional fields', function (): void {
        $img = imagecreatetruecolor(1, 1);
        imagefill($img, 0, 0, imagecolorallocate($img, 0, 0, 0));
        ob_start();
        imagepng($img);
        $pngBinary = ob_get_clean();
        imagedestroy($img);
        $base64 = base64_encode($pngBinary);

        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'processing',
                'version' => 'black-forest-labs/flux-2-max',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'flux/flux-2-max',
            'prompt' => 'A cyberpunk city at night',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                [
                    'type' => 'base64',
                    'payload' => $base64,
                    'reference' => 'style_ref',
                    'mime_type' => 'image/png',
                ],
            ],
            'resolution' => '2k',
            'aspect_ratio' => '16:9',
            'format' => 'webp',
            'quality' => 90,
            'model_settings' => [
                'safety_tolerance' => 2,
                'seed' => 42,
            ],
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'flux/flux-2-max')
            ->first();

        expect($record)->not->toBeNull();
    });

    it('returns 422 with unknown model', function (): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'unknown-org/unknown-model',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.model.0', 'Unknown or unsupported model.');
    });

    it('returns 422 with blank prompt after trim', function (): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'prompt' => '   ',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.prompt.0', 'The prompt field is required.');
    });

    it('returns 422 with unknown top-level field', function (): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'unknown_field' => 'should be rejected',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.unknown_field.0', "The 'unknown_field' field is not recognized.");
    });

    it('accepts resolution for GPT image models and maps to quality_mode', function (): void {
        Http::fake([
            'api.openai.com/*' => Http::response([
                'created' => time(),
                'data' => [['b64_json' => base64_encode('gpt-resolution')]],
            ], 200),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'openai/gpt-image-1.5',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'resolution' => '2k',
        ]);

        $response->assertStatus(202);
    });

    it('rejects resolution 5k before dispatch', function (): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'resolution' => '5k',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.resolution.0', 'The resolution must be one of: 0.5k, 1k, 2k, 3k, 4k.');
    });

    it('rejects extreme aspect_ratio values before dispatch', function (string $aspectRatio): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'aspect_ratio' => $aspectRatio,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    })->with([
        'ultra-wide' => '1000000:1',
        'ultra-tall' => '1:1000000',
        'zero-width' => '0:1',
        'zero-height' => '1:0',
        'malformed' => 'abc:def',
    ]);

    it('accepts resolution 2k for models with deterministic dimensions adaptation', function (): void {
        config([
            'services.black_forest_labs.api_key' => 'testing-bfl-key',
            'services.black_forest_labs.webhook_secret' => 'testing-bfl-webhook-secret',
        ]);

        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'processing',
                'version' => 'flux/flux-2-max',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'flux/flux-2-max',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'resolution' => '2k',
        ]);

        $response->assertStatus(202);
    });

    it('returns 422 with unsupported quality for model without quality support', function (): void {
        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'processing',
                'version' => 'google/nano-banana-2',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'quality' => 80,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 422 with missing required fields', function (): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'google/nano-banana-2',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('accepts a request with upload_id input images', function (): void {
        Storage::disk('local')->put('uploads/test.png', validPngBinary());
        $upload = ImageUploadRecord::factory()->create([
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'created_by_user_id' => (string) $this->user->getKey(),
            'disk' => 'local',
            'file_path' => 'uploads/test.png',
            'mime_type' => 'image/png',
            'size' => 15,
            'original_filename' => 'test.png',
            'expires_at' => now()->addDay(),
        ]);
        stagedUploadJournal($upload);

        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'starting',
                'version' => 'prunaai/p-image-edit',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                [
                    'type' => 'upload_id',
                    'payload' => (string) $upload->getKey(),
                    'reference' => 'input_1',
                ],
            ],
        ]);

        $response->assertStatus(202);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'prunaai/p-image-edit')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->request_payload)->toBeArray();

        $requestInputImages = $record->request_payload['input_images'] ?? [];
        expect($requestInputImages)->toHaveCount(1);
        expect($requestInputImages[0]['type'])->toBe('upload_id');
        expect($requestInputImages[0]['payload'])->toBe((string) $upload->getKey());
        expect($requestInputImages[0]['reference'])->toBe('input_1');

        $effectiveInputImages = $record->effective_payload['input_images'] ?? [];
        expect($effectiveInputImages)->toHaveCount(1);
        expect($effectiveInputImages[0]['type'])->toBe('upload_id');
        expect($effectiveInputImages[0]['payload'])->toBe((string) $upload->getKey());
        expect($effectiveInputImages[0]['reference'])->toBe('input_1');
        expect($effectiveInputImages[0]['mime_type'])->toBe('image/png');
        expect($effectiveInputImages[0]['payload'])->not->toBe('ZmFrZS1pbWFnZS1kYXRh');
    });

    it('returns 422 when upload_id record is not found', function (): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                [
                    'type' => 'upload_id',
                    'payload' => 'upl_'.(string) Str::ulid(),
                ],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $details = $response->json('error.details');
        expect($details['input_images.0.payload'])->toBe(['Upload record not found.']);
    });

    it('returns 422 when upload_id record is expired', function (): void {
        Storage::disk('local')->put('uploads/expired.png', validPngBinary());
        $upload = ImageUploadRecord::factory()->create([
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'created_by_user_id' => (string) $this->user->getKey(),
            'disk' => 'local',
            'file_path' => 'uploads/expired.png',
            'mime_type' => 'image/png',
            'size' => 15,
            'original_filename' => 'expired.png',
            'expires_at' => now()->subHour(),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                [
                    'type' => 'upload_id',
                    'payload' => (string) $upload->getKey(),
                ],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $details = $response->json('error.details');
        expect($details['input_images.0.payload'])->toBe(['Upload record not found.']);
    });

    it('returns 422 when upload_id payload format is not a valid ULID', function (): void {
        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                [
                    'type' => 'upload_id',
                    'payload' => 'not-a-valid-ulid',
                ],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $details = $response->json('error.details');
        expect($details['input_images.0.payload'])->toBe(['Upload ID format is not valid.']);
    });

    it('returns 422 when upload_id record file is missing from disk', function (): void {
        $upload = ImageUploadRecord::factory()->create([
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'created_by_user_id' => (string) $this->user->getKey(),
            'disk' => 'local',
            'file_path' => 'uploads/nonexistent.png',
            'mime_type' => 'image/png',
            'size' => 15,
            'original_filename' => 'nonexistent.png',
            'expires_at' => now()->addDay(),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                [
                    'type' => 'upload_id',
                    'payload' => (string) $upload->getKey(),
                ],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $details = $response->json('error.details');
        expect($details['input_images.0.payload'])->toBe(['Upload record file is no longer available.']);
    });

    it('returns 422 when aggregate upload size exceeds the safety budget', function (): void {
        $uploadIds = [];
        for ($i = 0; $i < 6; $i++) {
            Storage::disk('local')->put("uploads/big_{$i}.png", str_repeat('x', 1024));
            $upload = ImageUploadRecord::factory()->create([
                'project_id' => (string) $this->mediaProject->getKey(),
                'api_key_id' => (string) $this->mediaApiKey->getKey(),
                'created_by_user_id' => (string) $this->user->getKey(),
                'disk' => 'local',
                'file_path' => "uploads/big_{$i}.png",
                'mime_type' => 'image/png',
                'size' => 10 * 1024 * 1024,
                'original_filename' => "big_{$i}.png",
                'expires_at' => now()->addDay(),
            ]);
            $uploadIds[] = (string) $upload->getKey();
        }

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit these images',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => array_map(fn (string $id): array => [
                'type' => 'upload_id',
                'payload' => $id,
            ], $uploadIds),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $details = $response->json('error.details');
        expect($details['input_images'])->toBe(['The total size of uploaded images exceeds the maximum allowed aggregate budget.']);

        expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
    });

    it('accepts upload_id input images within the aggregate budget', function (): void {
        Storage::disk('local')->put('uploads/small_a.png', validPngBinary());
        Storage::disk('local')->put('uploads/small_b.png', validPngBinary());

        $uploads = [];
        foreach (['a', 'b'] as $letter) {
            $upload = ImageUploadRecord::factory()->create([
                'project_id' => (string) $this->mediaProject->getKey(),
                'api_key_id' => (string) $this->mediaApiKey->getKey(),
                'created_by_user_id' => (string) $this->user->getKey(),
                'disk' => 'local',
                'file_path' => "uploads/small_{$letter}.png",
                'mime_type' => 'image/png',
                'size' => 1,
                'original_filename' => "small_{$letter}.png",
                'expires_at' => now()->addDay(),
            ]);
            stagedUploadJournal($upload);
            $uploads[] = $upload;
        }

        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'starting',
                'version' => 'prunaai/p-image-edit',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit these images',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => array_map(fn (ImageUploadRecord $u): array => [
                'type' => 'upload_id',
                'payload' => (string) $u->getKey(),
            ], $uploads),
        ]);

        $response->assertStatus(202);
        expect(ImageGenerationRequestRecord::query()->count())->toBe(1);
    });

    it('returns 422 when repeated upload_id exceeds aggregate budget', function (): void {
        Storage::disk('local')->put('uploads/near_limit.png', str_repeat('x', 40 * 1024 * 1024));
        $upload = ImageUploadRecord::factory()->create([
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'created_by_user_id' => (string) $this->user->getKey(),
            'disk' => 'local',
            'file_path' => 'uploads/near_limit.png',
            'mime_type' => 'image/png',
            'size' => 40 * 1024 * 1024,
            'original_filename' => 'near_limit.png',
            'expires_at' => now()->addDay(),
        ]);

        $uploadId = (string) $upload->getKey();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit these images',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                ['type' => 'upload_id', 'payload' => $uploadId],
                ['type' => 'upload_id', 'payload' => $uploadId],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $details = $response->json('error.details');
        expect($details['input_images'])->toBe(['The total size of uploaded images exceeds the maximum allowed aggregate budget.']);

        expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
    });

    describe('input_images URL safety validation', function (): void {
        beforeEach(function (): void {
            app()->instance(
                DnsPinner::class,
                new class implements DnsPinner
                {
                    public function resolveSafeIp(string $url): ?string
                    {
                        return '93.184.216.34';
                    }
                },
            );
        });

        it('returns 422 when input_images URL targets localhost', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'google/nano-banana-2',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    ['type' => 'url', 'payload' => 'https://localhost/image.jpg'],
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');

            $details = $response->json('error.details');
            expect($details['input_images.0.payload'])->toBe(['Input image URL must not target private, reserved, or metadata network addresses.']);

            Http::assertNothingSent();
        });

        it('returns 422 when input_images URL targets private IPv4', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'google/nano-banana-2',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    ['type' => 'url', 'payload' => 'https://127.0.0.1/image.jpg'],
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');

            $details = $response->json('error.details');
            expect($details['input_images.0.payload'])->toBe(['Input image URL must not target private, reserved, or metadata network addresses.']);
        });

        it('returns 422 when input_images URL targets link-local address', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'google/nano-banana-2',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    ['type' => 'url', 'payload' => 'https://169.254.169.254/image.jpg'],
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');

            $details = $response->json('error.details');
            expect($details['input_images.0.payload'])->toBe(['Input image URL must not target private, reserved, or metadata network addresses.']);
        });

        it('returns 422 when input_images URL targets metadata hostname', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'google/nano-banana-2',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    ['type' => 'url', 'payload' => 'https://metadata.google.internal/image.jpg'],
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');

            $details = $response->json('error.details');
            expect($details['input_images.0.payload'])->toBe(['Input image URL must not target private, reserved, or metadata network addresses.']);
        });

        it('returns 422 when input_images URL resolves to private IP', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'google/nano-banana-2',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    ['type' => 'url', 'payload' => 'https://10.0.0.1/image.jpg'],
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');

            $details = $response->json('error.details');
            expect($details['input_images.0.payload'])->toBe(['Input image URL must not target private, reserved, or metadata network addresses.']);
        });

        it('returns 422 when input_images URL targets carrier-grade NAT range', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'google/nano-banana-2',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    ['type' => 'url', 'payload' => 'https://100.64.0.1/image.jpg'],
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');

            $details = $response->json('error.details');
            expect($details['input_images.0.payload'])->toBe(['Input image URL must not target private, reserved, or metadata network addresses.']);
        });

        it('returns 422 when input_images URL targets benchmarking range', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'google/nano-banana-2',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    ['type' => 'url', 'payload' => 'https://198.18.0.1/image.jpg'],
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');

            $details = $response->json('error.details');
            expect($details['input_images.0.payload'])->toBe(['Input image URL must not target private, reserved, or metadata network addresses.']);
        });

        it('returns 422 when input_images URL target is unresolvable', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'google/nano-banana-2',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    ['type' => 'url', 'payload' => 'https://nonexistent.internal.invalid/image.jpg'],
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');

            $details = $response->json('error.details');
            expect($details['input_images.0.payload'])->toBe(['Input image URL must not target private, reserved, or metadata network addresses.']);
        });

        it('accepts input_images with public HTTPS URL', function (): void {
            $factory = app(Factory::class);
            $ref = new ReflectionProperty($factory, 'stubCallbacks');
            $ref->setAccessible(true);
            $ref->setValue($factory, new Collection);

            Http::fake([
                'https://93.184.216.34/*' => Http::response(validPngBinary(), 200, ['Content-Type' => 'image/png']),
                'api.replicate.com/*' => Http::response(json_encode([
                    'id' => 'pred_'.Str::random(16),
                    'status' => 'starting',
                    'version' => 'prunaai/p-image-edit',
                ]), 201, ['Content-Type' => 'application/json']),
            ]);

            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'prunaai/p-image-edit',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    ['type' => 'url', 'payload' => 'https://93.184.216.34/img.jpg'],
                ],
            ]);

            $response->assertStatus(202);
        });
    });

    describe('input_images binary format validation', function (): void {
        $unsupportedBase64 = 'R0lGODlhAQABAIAAAP///wAAACH5BAAAAAAALAAAAAABAAEAAAICRAEAOw==';
        $validPngBase64 = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg==';

        it('rejects base64 input with unsupported binary format (GIF) before admission', function () use ($unsupportedBase64): void {
            Http::fake();

            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'prunaai/p-image-edit',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    [
                        'type' => 'base64',
                        'payload' => $unsupportedBase64,
                    ],
                ],
            ]);

            $response->assertStatus(422);
            expect($response->json('error.details')['input_images.0.payload'])->toBe(['Input image payload is not a supported PNG, JPEG, or WebP image.']);
            expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
        });

        it('finalizes asynchronously for upload_id input with unsupported binary format (GIF)', function () use ($unsupportedBase64): void {
            $gifBinary = base64_decode($unsupportedBase64, true);

            $upload = ImageUploadRecord::factory()->create([
                'project_id' => (string) $this->mediaProject->getKey(),
                'api_key_id' => (string) $this->mediaApiKey->getKey(),
                'created_by_user_id' => (string) $this->user->getKey(),
                'disk' => 'local',
                'file_path' => 'test-gif.gif',
                'original_filename' => 'test.gif',
                'mime_type' => 'image/png',
                'size' => strlen($gifBinary),
                'expires_at' => now()->addDay(),
            ]);
            stagedUploadJournal($upload);

            Storage::fake('local');
            Storage::disk('local')->put('test-gif.gif', $gifBinary);

            Http::fake();

            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'prunaai/p-image-edit',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    [
                        'type' => 'upload_id',
                        'payload' => (string) $upload->getKey(),
                    ],
                ],
            ]);

            $response->assertStatus(202);

            $record = ImageGenerationRequestRecord::query()->latest('created_at')->firstOrFail();

            expect($record->status)->toBe(GenerationStatus::Failed);
            expect($record->error_payload['code'])->toBe('provider_validation_error');
            expect($record->error_payload['message'])->toBe("Input image has unsupported format. Detected: 'image/gif'. Supported formats: png, jpeg, webp.");

        });

        it('finalizes asynchronously for URL input with unsupported binary format', function () use ($unsupportedBase64): void {
            $gifBinary = base64_decode($unsupportedBase64, true);

            Http::fake(function (Request $request) use ($gifBinary) {
                if (str_contains($request->url(), '93.184.216.34')) {
                    return new Illuminate\Http\Client\Response(
                        new Response(200, ['Content-Type' => 'image/gif'], $gifBinary)
                    );
                }
            });

            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'prunaai/p-image-edit',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    [
                        'type' => 'url',
                        'payload' => 'https://93.184.216.34/image.gif',
                    ],
                ],
            ]);

            $response->assertStatus(202);

            $record = ImageGenerationRequestRecord::query()->latest('created_at')->firstOrFail();

            expect($record->status)->toBe(GenerationStatus::Failed);
            expect($record->error_payload['code'])->toBe('provider_validation_error');
        });

        it('finalizes asynchronously for URL input when header says png but actual bytes are gif', function () use ($unsupportedBase64): void {
            $gifBinary = base64_decode($unsupportedBase64, true);

            $factory = app(Factory::class);
            $ref = new ReflectionProperty($factory, 'stubCallbacks');
            $ref->setAccessible(true);
            $ref->setValue($factory, new Collection);

            Http::fake([
                'https://93.184.216.34/*' => Http::response($gifBinary, 200, ['Content-Type' => 'image/png']),
                'https://example.com/webhook' => Http::response('', 204),
            ]);

            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'prunaai/p-image-edit',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    [
                        'type' => 'url',
                        'payload' => 'https://93.184.216.34/image.gif',
                    ],
                ],
            ]);

            $response->assertStatus(202);

            $record = ImageGenerationRequestRecord::query()->latest('created_at')->firstOrFail();

            expect($record->status)->toBe(GenerationStatus::Failed);
            expect($record->error_payload['code'])->toBe('provider_validation_error');
            expect($record->error_payload['message'])->toContain('unsupported binary format');
        });

        it('rejects prefixed data URI with unsupported actual binary (GIF disguised as PNG) before admission', function () use ($unsupportedBase64): void {
            $prefixedGifAsPng = 'data:image/png;base64,'.$unsupportedBase64;

            Http::fake();

            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'prunaai/p-image-edit',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    [
                        'type' => 'base64',
                        'payload' => $prefixedGifAsPng,
                    ],
                ],
            ]);

            $response->assertStatus(422);
            expect($response->json('error.details')['input_images.0.payload'])->toBe(['Input image payload is not a supported PNG, JPEG, or WebP image.']);
            expect(ImageGenerationRequestRecord::query()->count())->toBe(0);
        });

        it('accepts prefixed data URI when actual binary is valid PNG', function () use ($validPngBase64): void {
            $prefixedPng = 'data:image/png;base64,'.$validPngBase64;

            Http::fake([
                'api.replicate.com/*' => Http::response([
                    'id' => 'pred_'.Str::random(16),
                    'status' => 'starting',
                    'version' => 'prunaai/p-image-edit',
                ], 201),
            ]);

            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'prunaai/p-image-edit',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    [
                        'type' => 'base64',
                        'payload' => $prefixedPng,
                    ],
                ],
            ]);

            $response->assertStatus(202);
        });
    });

    describe('singular input_image field', function (): void {
        it('accepts input_image for flux/flux-kontext', function (): void {
            $factory = app(Factory::class);
            $ref = new ReflectionProperty($factory, 'stubCallbacks');
            $ref->setAccessible(true);
            $ref->setValue($factory, new Collection);

            Http::fake([
                'https://93.184.216.34/*' => Http::response(validPngBinary(), 200, ['Content-Type' => 'image/png']),
                'api.replicate.com/*' => Http::response([
                    'id' => 'pred_'.Str::random(16),
                    'status' => 'starting',
                    'version' => 'black-forest-labs/flux-kontext-max',
                ], 201),
            ]);

            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'flux/flux-kontext',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_image' => [
                    'type' => 'url',
                    'payload' => 'https://93.184.216.34/img.jpg',
                ],
            ]);

            $response->assertStatus(202);
        });

        it('rejects input_images for flux/flux-kontext single-image-only model', function (): void {
            Http::fake();

            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'flux/flux-kontext',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    ['type' => 'url', 'payload' => 'https://93.184.216.34/img.jpg'],
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');
        });

        it('returns 422 with associative input_images object instead of list', function (): void {
            Http::fake();

            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'google/nano-banana-2',
                'prompt' => 'Test prompt',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    'foo' => [
                        'type' => 'base64',
                        'payload' => 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg==',
                    ],
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');

            Http::assertNothingSent();
        });

        it('returns 422 when input_image and input_images are both present', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'google/nano-banana-2',
                'prompt' => 'Test prompt',
                'webhook_url' => 'https://example.com/webhook',
                'input_image' => [
                    'type' => 'url',
                    'payload' => 'https://example.com/img.jpg',
                ],
                'input_images' => [
                    ['type' => 'url', 'payload' => 'https://example.com/img2.jpg'],
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error')
                ->assertJsonPath('error.details.input_image.0', "The 'input_image' and 'input_images' fields are mutually exclusive.");
        });

        it('returns 422 when mask_image is present without input_image', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'google/nano-banana-2',
                'prompt' => 'Test prompt',
                'webhook_url' => 'https://example.com/webhook',
                'mask_image' => [
                    'type' => 'url',
                    'payload' => 'https://example.com/mask.jpg',
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error')
                ->assertJsonPath('error.details.mask_image.0', "The 'mask_image' field requires 'input_image' to be present.");
        });

        it('returns 422 when objects_image is present without input_image', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'google/nano-banana-2',
                'prompt' => 'Test prompt',
                'webhook_url' => 'https://example.com/webhook',
                'objects_image' => [
                    'type' => 'url',
                    'payload' => 'https://example.com/object.jpg',
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error')
                ->assertJsonPath('error.details.objects_image.0', "The 'objects_image' field requires 'input_image' to be present.");
        });

        it('returns 422 when mask_image is present with input_images', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'google/nano-banana-2',
                'prompt' => 'Test prompt',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    ['type' => 'url', 'payload' => 'https://example.com/img.jpg'],
                ],
                'mask_image' => [
                    'type' => 'url',
                    'payload' => 'https://example.com/mask.jpg',
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error')
                ->assertJsonPath('error.details.mask_image.0', "The 'mask_image' field cannot be present when 'input_images' is present.");
        });

        it('returns 422 when objects_image is present with input_images', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'google/nano-banana-2',
                'prompt' => 'Test prompt',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    ['type' => 'url', 'payload' => 'https://example.com/img.jpg'],
                ],
                'objects_image' => [
                    'type' => 'url',
                    'payload' => 'https://example.com/object.jpg',
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error')
                ->assertJsonPath('error.details.objects_image.0', "The 'objects_image' field cannot be present when 'input_images' is present.");
        });

        it('accepts input_image with upload_id within aggregate budget', function (): void {
            Storage::disk('local')->put('uploads/test.png', validPngBinary());
            $upload = ImageUploadRecord::factory()->create([
                'project_id' => (string) $this->mediaProject->getKey(),
                'api_key_id' => (string) $this->mediaApiKey->getKey(),
                'created_by_user_id' => (string) $this->user->getKey(),
                'disk' => 'local',
                'file_path' => 'uploads/test.png',
                'mime_type' => 'image/png',
                'size' => 15,
                'original_filename' => 'test.png',
                'expires_at' => now()->addDay(),
            ]);
            stagedUploadJournal($upload);

            Http::fake([
                'api.replicate.com/*' => Http::response([
                    'id' => 'pred_'.Str::random(16),
                    'status' => 'starting',
                    'version' => 'black-forest-labs/flux-kontext-max',
                ], 201),
            ]);

            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'flux/flux-kontext',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_image' => [
                    'type' => 'upload_id',
                    'payload' => (string) $upload->getKey(),
                ],
            ]);

            $response->assertStatus(202);
        });

        it('returns 422 when singular upload_id format is invalid', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'flux/flux-kontext',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_image' => [
                    'type' => 'upload_id',
                    'payload' => 'not-a-valid-ulid',
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');

            $details = $response->json('error.details');
            expect($details['input_image.payload'])->toBe(['Upload ID format is not valid.']);
        });

        it('returns 422 when singular upload_id record is expired', function (): void {
            Storage::disk('local')->put('uploads/expired.png', validPngBinary());
            $upload = ImageUploadRecord::factory()->create([
                'project_id' => (string) $this->mediaProject->getKey(),
                'api_key_id' => (string) $this->mediaApiKey->getKey(),
                'created_by_user_id' => (string) $this->user->getKey(),
                'disk' => 'local',
                'file_path' => 'uploads/expired.png',
                'mime_type' => 'image/png',
                'size' => 15,
                'original_filename' => 'expired.png',
                'expires_at' => now()->subHour(),
            ]);

            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'flux/flux-kontext',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_image' => [
                    'type' => 'upload_id',
                    'payload' => (string) $upload->getKey(),
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');

            $details = $response->json('error.details');
            expect($details['input_image.payload'])->toBe(['Upload record not found.']);
        });

        it('rejects a staged source that becomes unavailable during admission without creating usage or work', function (string $loss, string $field, string $message): void {
            Bus::fake();
            $upload = ImageUploadRecord::factory()->create([
                'project_id' => (string) $this->mediaProject->getKey(),
                'api_key_id' => (string) $this->mediaApiKey->getKey(),
                'disk' => 'local',
                'file_path' => 'uploads/staged.png',
                'expires_at' => now()->addHour(),
            ]);
            $journal = stagedUploadJournal($upload);
            $disk = Mockery::mock(Filesystem::class);
            $disk->shouldReceive('exists')->with($upload->file_path)->once()->andReturnTrue();
            $disk->shouldReceive('get')->with($upload->file_path)->once()->andReturnUsing(function () use ($upload, $journal, $loss): ?string {
                if ($loss === 'object missing') {
                    return null;
                }

                if ($loss === 'upload removed') {
                    ImageUploadRecord::query()->whereKey($upload->getKey())->delete();
                } elseif ($loss === 'upload expired') {
                    ImageUploadRecord::query()->whereKey($upload->getKey())->update(['expires_at' => now()->subMinute()]);
                } else {
                    $journal->update(['reclaim_token' => (string) Str::uuid(), 'reclaim_expires_at' => now()->addMinute()]);
                }

                return validPngBinary();
            });
            Storage::shouldReceive('disk')->with('local')->twice()->andReturn($disk);

            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'flux/flux-kontext',
                'providers' => ['replicate'],
                'prompt' => 'Edit the staged source',
                'webhook_url' => 'https://example.com/webhook',
                'input_image' => ['type' => 'upload_id', 'payload' => (string) $upload->getKey()],
            ])->assertUnprocessable();

            expect($response->json('error.details'))->toBe([$field => [$message]])
                ->and(ImageGenerationRequestRecord::query()->exists())->toBeFalse()
                ->and(ImageGenerationAttemptRecord::query()->exists())->toBeFalse()
                ->and(MediaBillingAggregate::query()->where('project_id', $this->mediaProject->getKey())->exists())->toBeFalse()
                ->and($journal->fresh()->request_id)->toBeNull()
                ->and($upload->fresh()?->request_id)->toBeNull();
            Bus::assertNothingDispatched();
            Http::assertNothingSent();
        })->with([
            'missing stored object' => ['object missing', 'input_image.payload', 'Upload record file is no longer available.'],
            'upload removed before lock' => ['upload removed', 'input_images', 'Upload record not found.'],
            'upload expired before lock' => ['upload expired', 'input_images', 'Upload record is not available for this generation.'],
            'journal reclaim started before lock' => ['journal reclaim', 'input_images', 'Upload record is not available for this generation.'],
        ]);

        it('includes singular upload_id in aggregate budget calculation', function (): void {
            Storage::disk('local')->put('uploads/near_limit.png', str_repeat('x', 40 * 1024 * 1024));
            $upload = ImageUploadRecord::factory()->create([
                'project_id' => (string) $this->mediaProject->getKey(),
                'api_key_id' => (string) $this->mediaApiKey->getKey(),
                'created_by_user_id' => (string) $this->user->getKey(),
                'disk' => 'local',
                'file_path' => 'uploads/near_limit.png',
                'mime_type' => 'image/png',
                'size' => 40 * 1024 * 1024,
                'original_filename' => 'near_limit.png',
                'expires_at' => now()->addDay(),
            ]);

            Storage::disk('local')->put('uploads/small.png', validPngBinary());
            $upload2 = ImageUploadRecord::factory()->create([
                'project_id' => (string) $this->mediaProject->getKey(),
                'api_key_id' => (string) $this->mediaApiKey->getKey(),
                'created_by_user_id' => (string) $this->user->getKey(),
                'disk' => 'local',
                'file_path' => 'uploads/small.png',
                'mime_type' => 'image/png',
                'size' => 15 * 1024 * 1024,
                'original_filename' => 'small.png',
                'expires_at' => now()->addDay(),
            ]);

            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'prunaai/p-image-edit',
                'prompt' => 'Edit these images',
                'webhook_url' => 'https://example.com/webhook',
                'input_image' => [
                    'type' => 'upload_id',
                    'payload' => (string) $upload->getKey(),
                ],
                'mask_image' => [
                    'type' => 'upload_id',
                    'payload' => (string) $upload2->getKey(),
                ],
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');

            $details = $response->json('error.details');
            expect($details['input_images'])->toBe(['The total size of uploaded images exceeds the maximum allowed aggregate budget.']);
        });
    });

    describe('disabled paired-image models', function (): void {
        it('returns 422 when flux/flux-tools/outpainting-v1 is requested', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'flux/flux-tools/outpainting-v1',
                'prompt' => 'Test prompt',
                'webhook_url' => 'https://example.com/webhook',
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');
        });

        it('returns 422 when flux/flux-tools/erase-v1 is requested', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'flux/flux-tools/erase-v1',
                'prompt' => 'Test prompt',
                'webhook_url' => 'https://example.com/webhook',
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');
        });

        it('returns 422 when flux/flux-tools/vto-v1 is requested', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'flux/flux-tools/vto-v1',
                'prompt' => 'Test prompt',
                'webhook_url' => 'https://example.com/webhook',
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');
        });

        it('returns 422 when flux/flux-pro-1.0-fill is requested', function (): void {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'flux/flux-pro-1.0-fill',
                'prompt' => 'Test prompt',
                'webhook_url' => 'https://example.com/webhook',
            ]);

            $response
                ->assertStatus(422)
                ->assertJsonPath('error.type', 'validation_error');
        });
    });
});

describe('input image binary validation branches', function (): void {
    $validPngBase64 = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg==';
    $jpegBinary = "\xFF\xD8\xFF\xE0\x00\x10JFIF\x00\x01";
    $webpBinary = "RIFF\x24\x00\x00\x00WEBPVP8 ";

    it('rejects an input image payload that is not valid base64', function (): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                ['type' => 'base64', 'payload' => 'not-valid-base64!!!'],
            ],
        ]);

        $response->assertStatus(422);
        expect($response->json('error.details')['input_images.0.payload'])->toBe(['Input image payload is not valid base64.']);
    });

    it('rejects a PNG payload whose declared mime type does not match', function () use ($validPngBase64): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                ['type' => 'base64', 'payload' => $validPngBase64, 'mime_type' => 'image/jpeg'],
            ],
        ]);

        $response->assertStatus(422);
        expect($response->json('error.details')['input_images.0.mime_type'])->toBe(['Input image mime type does not match the decoded payload.']);
    });

    it('detects a JPEG payload and rejects a mismatched declared mime type', function () use ($jpegBinary): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                ['type' => 'base64', 'payload' => base64_encode($jpegBinary), 'mime_type' => 'image/png'],
            ],
        ]);

        $response->assertStatus(422);
        expect($response->json('error.details')['input_images.0.mime_type'])->toBe(['Input image mime type does not match the decoded payload.']);
    });

    it('detects a WebP payload and rejects a mismatched declared mime type', function () use ($webpBinary): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'prunaai/p-image-edit',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                ['type' => 'base64', 'payload' => base64_encode($webpBinary), 'mime_type' => 'image/png'],
            ],
        ]);

        $response->assertStatus(422);
        expect($response->json('error.details')['input_images.0.mime_type'])->toBe(['Input image mime type does not match the decoded payload.']);
    });

    it('accepts JPEG and WebP payloads with matching mime types', function () use ($jpegBinary, $webpBinary): void {
        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'starting',
                'version' => 'prunaai/p-image-edit',
            ], 201),
        ]);

        foreach ([['image/jpeg', $jpegBinary], ['image/webp', $webpBinary]] as [$mime, $binary]) {
            $response = $this->postJson('/api/v1/images/generations', [
                'model' => 'prunaai/p-image-edit',
                'prompt' => 'Edit this image',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    ['type' => 'base64', 'payload' => base64_encode($binary), 'mime_type' => $mime],
                ],
            ]);

            $response->assertStatus(202);
        }
    });
});

describe('singular input_image binary validation', function (): void {
    $validPngBase64 = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg==';
    $gifBase64 = 'R0lGODlhAQABAIAAAP///wAAACH5BAAAAAAALAAAAAABAAEAAAICRAEAOw==';

    it('rejects invalid base64 for the singular input_image field', function (): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'flux/flux-kontext',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_image' => ['type' => 'base64', 'payload' => 'not-valid-base64!!!'],
        ]);

        $response->assertStatus(422);
        expect($response->json('error.details')['input_image.payload'])->toBe(['Input image payload is not valid base64.']);
    });

    it('rejects an unsupported binary format for the singular input_image field', function () use ($gifBase64): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'flux/flux-kontext',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_image' => ['type' => 'base64', 'payload' => $gifBase64],
        ]);

        $response->assertStatus(422);
        expect($response->json('error.details')['input_image.payload'])->toBe(['Input image payload is not a supported PNG, JPEG, or WebP image.']);
    });

    it('rejects a mismatched declared mime type for the singular input_image field', function () use ($validPngBase64): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'flux/flux-kontext',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_image' => ['type' => 'base64', 'payload' => $validPngBase64, 'mime_type' => 'image/webp'],
        ]);

        $response->assertStatus(422);
        expect($response->json('error.details')['input_image.mime_type'])->toBe(['Input image mime type does not match the decoded payload.']);
    });

    it('accepts a valid singular input_image payload with a matching mime type', function () use ($validPngBase64): void {
        $factory = app(Factory::class);
        $ref = new ReflectionProperty($factory, 'stubCallbacks');
        $ref->setAccessible(true);
        $ref->setValue($factory, new Collection);

        Http::fake([
            'api.replicate.com/*' => Http::response([
                'id' => 'pred_'.Str::random(16),
                'status' => 'starting',
                'version' => 'black-forest-labs/flux-kontext-max',
            ], 201),
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'flux/flux-kontext',
            'prompt' => 'Edit this image',
            'webhook_url' => 'https://example.com/webhook',
            'input_image' => ['type' => 'base64', 'payload' => $validPngBase64, 'mime_type' => 'image/png'],
        ]);

        $response->assertStatus(202);
    });
});
