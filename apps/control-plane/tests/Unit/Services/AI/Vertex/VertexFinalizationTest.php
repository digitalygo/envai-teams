<?php

declare(strict_types=1);

use App\Events\AI\ImageGenerationFinalized;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Providers\Vertex\Images\NanoBanana2;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Storage;

beforeEach(function (): void {
    Event::fake();
    Storage::fake('public');
    config()->set('filesystems.default', 'public');
});

describe('Vertex result finalization', function (): void {
    it('finalizes a record with binary image from response', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->status = GenerationStatus::Accepted;
        $record->request_payload = ['prompt' => 'test prompt'];
        $record->expires_at = now()->addHours(2);
        $record->save();

        $modelDriver = app(NanoBanana2::class);

        $fakeResponse = [
            'candidates' => [
                [
                    'content' => [
                        'parts' => [
                            ['text' => 'Generated image:'],
                            [
                                'inlineData' => [
                                    'mimeType' => 'image/png',
                                    'data' => base64_encode('binary-image-content'),
                                ],
                            ],
                        ],
                    ],
                ],
            ],
        ];

        $response = $modelDriver->normalizeSuccess($fakeResponse, $record);

        expect($response->images)->toHaveCount(1);
        expect($response->images[0]->binaryPayload)->toBe('binary-image-content');

        $lifecycle = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: $response,
        );

        $finalizer = app(ResultFinalizer::class);
        $result = $finalizer->finalize($record, $lifecycle);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->result_payload)->not->toBeNull();
        expect($result->result_files)->not->toBeNull();
        expect($result->result_files)->toHaveCount(1);
        expect($result->completed_at)->not->toBeNull();

        Storage::disk('public')->assertExists($result->result_files[0]['object_key']);
        expect(Storage::disk('public')->get($result->result_files[0]['object_key']))->toBe('binary-image-content');

        Event::assertDispatched(ImageGenerationFinalized::class);
    });
});
