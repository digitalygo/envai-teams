<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Base\AbstractModelDriver;
use App\Services\AI\Base\AbstractProviderDriver;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\DuplicateModelCodeException;
use App\Services\AI\Exceptions\UnknownModelException;
use App\Services\AI\Helpers\AspectRatioNormalizer;
use App\Services\AI\Helpers\CanonicalResolutionTier;
use App\Services\AI\Helpers\ImageFormatConverter;
use App\Services\AI\Helpers\ImageInputNormalizer;
use App\Services\AI\Helpers\ResolutionNormalizer;
use App\Services\AI\ProviderRegistry;
use Illuminate\Http\Client\Factory;
use Illuminate\Http\Client\PendingRequest;
use Illuminate\Http\Request;

describe('ProviderRegistry', function (): void {
    it('builds model map from providers', function (): void {
        $providerA = new class extends FakeProviderDriver
        {
            public function key(): string
            {
                return 'alpha';
            }

            public function models(): array
            {
                return ['a/model-1' => FakeModelDriver::class];
            }
        };

        $providerB = new class extends FakeProviderDriver
        {
            public function key(): string
            {
                return 'beta';
            }

            public function models(): array
            {
                return ['b/model-2' => FakeModelDriver::class];
            }
        };

        $registry = new ProviderRegistry([$providerA, $providerB]);
        $registry->boot();

        $map = $registry->getModelMap();
        expect($map)->toHaveKeys(['a/model-1', 'b/model-2']);
        expect($map['a/model-1']['provider'])->toBe('alpha');
        expect($map['b/model-2']['provider'])->toBe('beta');
    });

    it('throws on duplicate model codes', function (): void {
        $providerA = new class extends FakeProviderDriver
        {
            public function key(): string
            {
                return 'alpha';
            }

            public function models(): array
            {
                return ['shared/model' => FakeModelDriver::class];
            }
        };

        $providerB = new class extends FakeProviderDriver
        {
            public function key(): string
            {
                return 'beta';
            }

            public function models(): array
            {
                return ['shared/model' => FakeModelDriver::class];
            }
        };

        $registry = new ProviderRegistry([$providerA, $providerB]);

        $registry->assertUniqueModelCodes();
    })->throws(DuplicateModelCodeException::class);

    it('resolves model to correct provider and driver pair', function (): void {
        $providerA = new class extends FakeProviderDriver
        {
            public function key(): string
            {
                return 'alpha';
            }

            public function models(): array
            {
                return ['a/model-1' => FakeModelDriver::class];
            }
        };

        $registry = new ProviderRegistry([$providerA]);
        $pair = $registry->resolveModel('a/model-1');

        expect($pair->providerDriver->key())->toBe('alpha');
        expect($pair->modelDriver)->toBeInstanceOf(FakeModelDriver::class);
    });

    it('throws on unknown model', function (): void {
        $providerA = new class extends FakeProviderDriver
        {
            public function key(): string
            {
                return 'alpha';
            }

            public function models(): array
            {
                return ['a/model-1' => FakeModelDriver::class];
            }
        };

        $registry = new ProviderRegistry([$providerA]);

        $registry->resolveModel('unknown/model');
    })->throws(UnknownModelException::class);
});

abstract class FakeProviderDriver extends AbstractProviderDriver
{
    public function __construct()
    {
        parent::__construct(app(Factory::class));
    }

    public function submit(ImageGenerationRequestRecord $record, AbstractModelDriver $modelDriver, array $payload): ProviderSubmissionResultData
    {
        return new ProviderSubmissionResultData(null, null, GenerationStatus::Submitted);
    }

    public function verifyWebhook(Request $request): void {}

    public function parseWebhook(Request $request): ProviderWebhookEnvelopeData
    {
        return new ProviderWebhookEnvelopeData(null, null, null, null, []);
    }

    public function poll(ImageGenerationRequestRecord $record): ProviderWebhookEnvelopeData
    {
        return new ProviderWebhookEnvelopeData(null, null, null, null, []);
    }

    protected function pendingRequest(): PendingRequest
    {
        return $this->http->baseUrl('https://test.example');
    }
}

final class FakeModelDriver extends AbstractModelDriver
{
    public function __construct()
    {
        parent::__construct(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );
    }

    public static function model(): string
    {
        return 'test/model';
    }

    public static function canonicalModel(): string
    {
        return 'test/model';
    }

    public static function provider(): string
    {
        return 'test';
    }

    public static function capability(): string
    {
        return 'images';
    }

    public static function upstreamModel(): string
    {
        return 'test/model';
    }

    public function supportedFields(): array
    {
        return [];
    }

    public function requiredFields(): array
    {
        return [];
    }

    public function defaultValues(): array
    {
        return [];
    }

    public function modelSettingsSchema(): array
    {
        return [];
    }

    public function normalizeRequest(ImageGenerationRequestData $request): ImageGenerationRequestData
    {
        return $request;
    }

    public function calculatePrice(ImageGenerationRequestRecord $record, ImageGenerationResponseData $response): ?PriceData
    {
        return null;
    }
}
