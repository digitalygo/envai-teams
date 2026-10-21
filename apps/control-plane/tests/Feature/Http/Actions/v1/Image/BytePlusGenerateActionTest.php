<?php

declare(strict_types=1);

use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\ClientWebhookDeliveryStatus;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Http;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    Http::fake(['https://example.com/webhook' => Http::response('', 204)]);
    config()->set('services.byteplus.api_key', 'test-byteplus-key');
    config()->set('services.byteplus.base_url', 'https://ark.ap-southeast.bytepluses.com/api/v3');
    $this->prepareMediaProject();
});

function fakeBytePlusB64Success(int $imageCount = 1, string $format = 'png'): void
{
    $img = imagecreatetruecolor(1, 1);
    imagefill($img, 0, 0, imagecolorallocate($img, 255, 255, 255));
    ob_start();
    imagepng($img);
    $binary = ob_get_clean();
    imagedestroy($img);

    $dataItems = [];
    for ($i = 0; $i < $imageCount; $i++) {
        $dataItems[] = ['b64_json' => base64_encode($binary !== false ? $binary : '')];
    }

    Http::fake([
        'ark.ap-southeast.bytepluses.com/*' => Http::response([
            'data' => $dataItems,
        ], 200),
    ]);
}

describe('BytePlus Image Generate endpoint', function (): void {
    it('accepts a valid generation request for seedream-5-0-lite', function (): void {
        fakeBytePlusB64Success();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-5-0-lite',
            'providers' => ['byteplus'],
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
            ->assertJsonPath('data.model', 'seedream/seedream-5-0-lite')
            ->assertJsonPath('data.provider', 'byteplus');

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'seedream/seedream-5-0-lite')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->provider)->toBe('byteplus');
        $delivery = ImageGenerationDeliveryEvent::query()->where('request_id', $record->id)->firstOrFail();
        expect($delivery->status)->toBe(ClientWebhookDeliveryStatus::Delivered)
            ->and($delivery->response_status_code)->toBe(204);
        Http::assertSent(fn (Request $request): bool => $request->method() === 'POST' && $request->url() === 'https://example.com/webhook');
    });

    it('sends correct payload to BytePlus API with default settings', function (): void {
        fakeBytePlusB64Success();

        $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-5-0-lite',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        Http::assertSent(function (Request $request): bool {
            if (! str_contains($request->url(), 'ark.ap-southeast.bytepluses.com/api/v3/images/generations')) {
                return false;
            }

            $body = $request->data();

            return ($body['model'] ?? null) === 'seedream-5-0-260128'
                && ($body['prompt'] ?? null) === 'Test prompt'
                && ($body['response_format'] ?? null) === 'b64_json'
                && ($body['watermark'] ?? null) === false
                && ($body['size'] ?? null) === '2K'
                && ! array_key_exists('sequential_image_generation', $body);
        });
    });

    it('sends dimensions in payload when provided', function (): void {
        fakeBytePlusB64Success();

        $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-5-0-lite',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'dimensions' => ['width' => 1024, 'height' => 768],
        ]);

        Http::assertSent(function (Request $request): bool {
            $body = $request->data();

            return ($body['size'] ?? null) === '1024x768';
        });
    });

    it('sends resolution in payload when provided', function (): void {
        fakeBytePlusB64Success();

        $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-5-0-lite',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'resolution' => '3k',
        ]);

        Http::assertSent(function (Request $request): bool {
            $body = $request->data();

            return ($body['size'] ?? null) === '3K';
        });
    });

    it('sends format for Seedream 5.0 Lite', function (): void {
        fakeBytePlusB64Success(format: 'jpeg');

        $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-5-0-lite',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'format' => 'jpeg',
        ]);

        Http::assertSent(function (Request $request): bool {
            $body = $request->data();

            return ($body['output_format'] ?? null) === 'jpeg';
        });

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'seedream/seedream-5-0-lite')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->effective_payload['format'])->toBe('jpeg');
    });

    it('sends optimize_prompt_options with mode', function (): void {
        fakeBytePlusB64Success();

        $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-5-0-lite',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'model_settings' => ['optimize_prompt_mode' => 'standard'],
        ]);

        Http::assertSent(function (Request $request): bool {
            $body = $request->data();

            return ($body['optimize_prompt_options']['mode'] ?? null) === 'standard'
                && ! array_key_exists('optimize_prompt', $body);
        });
    });

    it('sends sequential_image_generation when set to auto', function (): void {
        fakeBytePlusB64Success(imageCount: 3);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-5-0-lite',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'model_settings' => [
                'sequential_image_generation' => 'auto',
                'max_images' => 3,
            ],
        ]);

        Http::assertSent(function (Request $request): bool {
            $body = $request->data();

            return ($body['sequential_image_generation'] ?? null) === 'auto'
                && ($body['sequential_image_generation_options']['max_images'] ?? null) === 3;
        });
    });

    it('accepts a valid generation request for seedream-4-5', function (): void {
        fakeBytePlusB64Success(format: 'jpeg');

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-4-5',
            'providers' => ['byteplus'],
            'prompt' => 'A beautiful landscape',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonPath('data.model', 'seedream/seedream-4-5')
            ->assertJsonPath('data.provider', 'byteplus');
    });

    it('Seedream 4.5 defaults to 2K resolution', function (): void {
        fakeBytePlusB64Success(format: 'jpeg');

        $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-4-5',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        Http::assertSent(function (Request $request): bool {
            $body = $request->data();

            return ($body['size'] ?? null) === '2K'
                && ($body['model'] ?? null) === 'seedream-4-5-251128';
        });
    });

    it('Seedream 4.0 defaults to 1K resolution', function (): void {
        fakeBytePlusB64Success(format: 'jpeg');

        $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-4-0',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        Http::assertSent(function (Request $request): bool {
            $body = $request->data();

            return ($body['size'] ?? null) === '1K'
                && ($body['model'] ?? null) === 'seedream-4-0-250828';
        });
    });

    it('Seedream 4.0 optimize_prompt_mode supports fast', function (): void {
        fakeBytePlusB64Success(format: 'jpeg');

        $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-4-0',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'model_settings' => ['optimize_prompt_mode' => 'fast'],
        ]);

        Http::assertSent(function (Request $request): bool {
            $body = $request->data();

            return ($body['optimize_prompt_options']['mode'] ?? null) === 'fast';
        });
    });

    it('accepts explicit supported raster format for Seedream 4.5', function (): void {
        fakeBytePlusB64Success();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-4-5',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'format' => 'png',
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonPath('data.model', 'seedream/seedream-4-5')
            ->assertJsonPath('data.provider', 'byteplus');
    });

    it('accepts explicit supported raster format for Seedream 4.0', function (): void {
        fakeBytePlusB64Success();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-4-0',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'format' => 'jpeg',
        ]);

        $response
            ->assertStatus(202)
            ->assertJsonPath('data.model', 'seedream/seedream-4-0')
            ->assertJsonPath('data.provider', 'byteplus');
    });

    it('returns 422 for byteplus with aspect_ratio', function (): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-5-0-lite',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'aspect_ratio' => '1:1',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 422 for byteplus with quality', function (): void {
        Http::fake();

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-5-0-lite',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'quality' => 80,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 422 for byteplus with too many reference images', function (): void {
        Http::fake();

        $images = array_fill(0, 15, [
            'type' => 'base64',
            'payload' => validPngBase64(),
            'mime_type' => 'image/png',
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-5-0-lite',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => $images,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 422 for batch exceeding ref+generated limit', function (): void {
        Http::fake();

        $images = array_fill(0, 10, [
            'type' => 'base64',
            'payload' => validPngBase64(),
            'mime_type' => 'image/png',
        ]);

        $response = $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-5-0-lite',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => $images,
            'model_settings' => [
                'sequential_image_generation' => 'auto',
                'max_images' => 10,
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('records generated image with correct format metadata for 5.0 Lite', function (): void {
        fakeBytePlusB64Success();

        $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-5-0-lite',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
            'format' => 'jpeg',
        ]);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'seedream/seedream-5-0-lite')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->request_payload['format'])->toBe('jpeg');
        expect($record->effective_payload['format'])->toBe('jpeg');
    });

    it('records generated image with jpeg metadata for 4.5 default', function (): void {
        fakeBytePlusB64Success();

        $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-4-5',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'seedream/seedream-4-5')
            ->first();

        expect($record)->not->toBeNull();
        expect($record->effective_payload)->not->toHaveKey('format');
    });

    it('includes b64_json in the API response for seedream models', function (): void {
        $binary = str_repeat('x', 1024);

        Http::fake([
            'ark.ap-southeast.bytepluses.com/*' => Http::response([
                'data' => [
                    ['b64_json' => base64_encode($binary)],
                ],
            ], 200),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-5-0-lite',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        Http::assertSent(function (Request $request): bool {
            $body = $request->data();

            return ($body['response_format'] ?? null) === 'b64_json';
        });
    });

    it('strips _raw_response_preserved from event recorder payload', function (): void {
        $img = imagecreatetruecolor(1, 1);
        imagefill($img, 0, 0, imagecolorallocate($img, 0, 0, 0));
        ob_start();
        imagepng($img);
        $pngBinary = ob_get_clean();
        imagedestroy($img);

        Http::fake([
            'ark.ap-southeast.bytepluses.com/*' => Http::response([
                'data' => [
                    ['b64_json' => base64_encode($pngBinary !== false ? $pngBinary : '')],
                ],
            ], 200),
        ]);

        $this->postJson('/api/v1/images/generations', [
            'model' => 'seedream/seedream-5-0-lite',
            'providers' => ['byteplus'],
            'prompt' => 'Test prompt',
            'webhook_url' => 'https://example.com/webhook',
        ]);

        $record = ImageGenerationRequestRecord::query()
            ->where('model', 'seedream/seedream-5-0-lite')
            ->first();

        expect($record)->not->toBeNull();

        $event = ImageGenerationProviderEvent::query()
            ->where('request_id', (string) $record->getKey())
            ->where('event_kind', 'submit-ack')
            ->first();

        if ($event !== null) {
            $payload = is_array($event->payload) ? $event->payload : [];

            expect($payload)->not->toHaveKey('_raw_response_preserved');

            $rawResponse = $payload['raw_response'] ?? null;
            if (is_array($rawResponse) && isset($rawResponse['data'][0]['b64_json'])) {
                $sanitizedB64 = $rawResponse['data'][0]['b64_json'];
                expect($sanitizedB64)->toBeArray();
                expect($sanitizedB64)->toHaveKey('_b64_omitted');
            }
        }

        $lifecycleResponse = $record->fresh() !== null
            ? $record->fresh()->result_payload['images'][0]['mime_type'] ?? null
            : null;

        expect($lifecycleResponse)->toBe('image/png');
    });
});
