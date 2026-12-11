<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;
use App\Services\AI\Routing\RoutingDecisionData;
use App\Services\Billing\Internal\Quote\ImageGenerationQuoteService;
use Tests\Support\BillingFixtures;

uses(BillingFixtures::class);

final class BillingImageQuoteFixtureDriver
{
    public static string $source = 'openai_direct';

    public static function provider(): string
    {
        return 'fixture';
    }

    public function normalizeRequest(ImageGenerationRequestData $request): ImageGenerationRequestData
    {
        return $request;
    }

    public function calculatePrice(ImageGenerationRequestRecord $record, ImageGenerationResponseData $response): ?PriceData
    {
        return new PriceData(211_000, 'USD', self::$source);
    }
}

function billingImageQuoteDecision(): RoutingDecisionData
{
    return new RoutingDecisionData(
        'fixture/image',
        'fixture',
        'fixture/image',
        BillingImageQuoteFixtureDriver::class,
        BillingImageQuoteFixtureDriver::class,
        1.0,
        null,
        [],
        'fixture',
    );
}

function billingImageQuoteRequest(): ImageGenerationRequestData
{
    return new ImageGenerationRequestData('fixture/image', 'a private image prompt', 'https://example.test/image-ready');
}

it('quotes a known static image catalog price source', function (): void {
    BillingImageQuoteFixtureDriver::$source = 'openai_direct';
    $record = new ImageGenerationRequestRecord;

    $quote = app(ImageGenerationQuoteService::class)->quote($record, billingImageQuoteRequest(), billingImageQuoteDecision());

    expect($quote->maximumAmount)->toBe('0.211000000000');
});

it('fails closed for an untrusted image price source', function (): void {
    BillingImageQuoteFixtureDriver::$source = 'untrusted_source';
    $record = new ImageGenerationRequestRecord;

    expect($this->billingException(fn (): mixed => app(ImageGenerationQuoteService::class)->quote(
        $record,
        billingImageQuoteRequest(),
        billingImageQuoteDecision(),
    ))->errorCode)->toBe('billing_quote_unavailable');
});
