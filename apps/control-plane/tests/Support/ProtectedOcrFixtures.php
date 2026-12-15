<?php

declare(strict_types=1);

function protectedOcrAttemptTariff(): array
{
    return [
        'id' => 'mistral-ocr-4-1-pages',
        'version' => 'ocr41-standard-2026-11-v1',
        'provider_account' => 'test-account',
        'model' => 'mistral-ocr-4-1',
        'unit' => 'pages_processed',
        'currency' => 'USD',
        'unit_price' => '0.004',
        'minimum_units' => '1',
        'rounding_step' => '1',
    ];
}

function protectedOcrAttemptReceipt(): array
{
    return [
        'response' => [
            'model' => 'mistral-ocr-4-1',
            'pages' => [
                ['index' => 0, 'markdown' => 'SYNTHETIC-OCR-TEXT-9f2e synthetic page', 'images' => []],
            ],
            'usage_info' => ['pages_processed' => 1, 'doc_size_bytes' => 42],
        ],
        'request_id' => 'synthetic-ocr-request-7c1d',
    ];
}
