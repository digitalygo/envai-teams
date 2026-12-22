<?php

declare(strict_types=1);

use App\Services\ChatAttachments\ProtectedOcrReceipt;
use App\Services\Wiki\WikiException;
use Illuminate\Contracts\Encryption\Encrypter;

function protectedOcrReceiptTestContext(): array
{
    return [
        'project_id' => 'prj_01ARZ3NDEKTSV4RRFFQ69G5FAV0',
        'workspace_id' => 'wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV1',
        'chat_id' => 'cht_01ARZ3NDEKTSV4RRFFQ69G5FAV2',
        'input_id' => 'cmi_01ARZ3NDEKTSV4RRFFQ69G5FAV3',
        'attachment_id' => 'catt_01ARZ3NDEKTSV4RRFFQ69G5FAV4',
        'revision' => 3,
        'original_sha256' => '0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef',
        'attempt_id' => 'wca_01ARZ3NDEKTSV4RRFFQ69G5FAV5',
    ];
}

function protectedOcrReceiptTestReceipt(?string $requestId = 'synthetic-request-9c1e-secret'): array
{
    return [
        'response' => [
            'model' => 'mistral-ocr-4-1',
            'pages' => [
                ['index' => 0, 'markdown' => 'SYNTHETIC-SECRET-OCR-CONTENT-7f3a ordinary page', 'images' => []],
            ],
            'usage_info' => ['pages_processed' => 1, 'doc_size_bytes' => 42],
        ],
        'request_id' => $requestId,
    ];
}

it('seals and opens a bounded receipt with exact context and billing usage evidence', function (): void {
    $codec = app(ProtectedOcrReceipt::class);
    $receipt = protectedOcrReceiptTestReceipt();
    $context = protectedOcrReceiptTestContext();
    $sealed = $codec->seal($receipt, $context);
    expect($sealed)->toBeString()->not->toBe('');
    $opened = $codec->open($sealed, $context);
    expect(array_keys($opened))->toBe(['response', 'request_id'])
        ->and($opened)->toBe($receipt)
        ->and($opened['response']['model'])->toBe('mistral-ocr-4-1')
        ->and($opened['response']['usage_info'])->toBe(['pages_processed' => 1, 'doc_size_bytes' => 42])
        ->and($opened['request_id'])->toBe('synthetic-request-9c1e-secret');
});

it('round-trips a null request id for later billing', function (): void {
    $codec = app(ProtectedOcrReceipt::class);
    $receipt = protectedOcrReceiptTestReceipt(null);
    $sealed = $codec->seal($receipt, protectedOcrReceiptTestContext());
    $opened = $codec->open($sealed, protectedOcrReceiptTestContext());
    expect($opened)->toBe($receipt)->and($opened['request_id'])->toBeNull();
});

it('round-trips a legitimate decimal and unicode receipt', function (): void {
    $codec = app(ProtectedOcrReceipt::class);
    $receipt = protectedOcrReceiptTestReceipt();
    $receipt['response']['confidence'] = 1.0;
    $receipt['response']['pages'][0]['markdown'] = 'SYNTHETIC café — naïve page';
    $sealed = $codec->seal($receipt, protectedOcrReceiptTestContext());
    $opened = $codec->open($sealed, protectedOcrReceiptTestContext());
    expect($opened)->toBe($receipt)
        ->and($opened['response']['confidence'])->toBe(1.0)
        ->and($opened['response']['pages'][0]['markdown'])->toBe('SYNTHETIC café — naïve page');
});

it('keeps the raw original out of the ciphertext', function (): void {
    $codec = app(ProtectedOcrReceipt::class);
    $context = protectedOcrReceiptTestContext();
    $sealed = $codec->seal(protectedOcrReceiptTestReceipt(), $context);
    expect($sealed)->not->toContain('SYNTHETIC-SECRET-OCR-CONTENT-7f3a', 'synthetic-request-9c1e-secret', $context['original_sha256']);
});

it('rejects every tampered context field on open without leaking raw content', function (): void {
    $codec = app(ProtectedOcrReceipt::class);
    $context = protectedOcrReceiptTestContext();
    $sealed = $codec->seal(protectedOcrReceiptTestReceipt(), $context);
    $tampered = [
        'project_id' => 'prj_01ARZ3NDEKTSV4RRFFQ69G5FAV9',
        'workspace_id' => 'wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV9',
        'chat_id' => 'cht_01ARZ3NDEKTSV4RRFFQ69G5FAV9',
        'input_id' => 'cmi_01ARZ3NDEKTSV4RRFFQ69G5FAV9',
        'attachment_id' => 'catt_01ARZ3NDEKTSV4RRFFQ69G5FAV9',
        'revision' => 4,
        'original_sha256' => str_repeat('f', 64),
        'attempt_id' => 'wca_01ARZ3NDEKTSV4RRFFQ69G5FAV9',
    ];
    foreach ($tampered as $field => $value) {
        $other = $context;
        $other[$field] = $value;
        try {
            $codec->open($sealed, $other);
            $this->fail('A tampered '.$field.' was accepted');
        } catch (WikiException $error) {
            expect($error->errorCode)->toBe('protected_ocr_receipt_invalid')
                ->and($error->status)->toBe(503)
                ->and($error->getMessage())->not->toContain('SYNTHETIC-SECRET-OCR-CONTENT-7f3a', 'synthetic-request-9c1e-secret');
        }
    }
});

it('rejects an oversize raw receipt before encryption', function (): void {
    config(['wiki_conversion.provider_response_max_bytes' => 256]);
    $codec = app(ProtectedOcrReceipt::class);
    expect(fn () => $codec->seal(protectedOcrReceiptTestReceipt(), protectedOcrReceiptTestContext()))
        ->toThrow(WikiException::class, 'protected ocr receipt invalid');
});

it('rejects an oversize sealed value before decryption', function (): void {
    config(['wiki_conversion.provider_response_max_bytes' => 256]);
    $codec = app(ProtectedOcrReceipt::class);
    expect(fn () => $codec->open(str_repeat('A', 20000), protectedOcrReceiptTestContext()))
        ->toThrow(WikiException::class, 'protected ocr receipt invalid');
});

it('rejects an oversize decrypted receipt after the ciphertext check', function (): void {
    $codec = app(ProtectedOcrReceipt::class);
    $context = protectedOcrReceiptTestContext();
    $sealed = $codec->seal(protectedOcrReceiptTestReceipt(), $context);
    config(['wiki_conversion.provider_response_max_bytes' => 256]);
    expect(fn () => $codec->open($sealed, $context))->toThrow(WikiException::class, 'protected ocr receipt invalid');
});

it('rejects empty, truncated and corrupt sealed values', function (): void {
    $codec = app(ProtectedOcrReceipt::class);
    $context = protectedOcrReceiptTestContext();
    $sealed = $codec->seal(protectedOcrReceiptTestReceipt(), $context);
    expect(fn () => $codec->open('', $context))->toThrow(WikiException::class, 'protected ocr receipt invalid');
    expect(fn () => $codec->open('not-a-sealed-value', $context))->toThrow(WikiException::class, 'protected ocr receipt invalid');
    expect(fn () => $codec->open(substr($sealed, 0, -4), $context))->toThrow(WikiException::class, 'protected ocr receipt invalid');
    $corrupt = $sealed;
    $position = intdiv(strlen($corrupt), 2);
    $corrupt[$position] = $corrupt[$position] === 'A' ? 'B' : 'A';
    expect(fn () => $codec->open($corrupt, $context))->toThrow(WikiException::class, 'protected ocr receipt invalid');
});

it('rejects a wrong version and wrong purpose inside the envelope', function (): void {
    $codec = app(ProtectedOcrReceipt::class);
    $context = protectedOcrReceiptTestContext();
    $receipt = protectedOcrReceiptTestReceipt();
    $encrypter = app(Encrypter::class);
    $wrongVersion = $encrypter->encryptString(json_encode(['v' => 2, 'purpose' => 'protected_ocr_receipt', ...$context, 'response' => $receipt['response'], 'request_id' => $receipt['request_id']], JSON_THROW_ON_ERROR));
    expect(fn () => $codec->open($wrongVersion, $context))->toThrow(WikiException::class, 'protected ocr receipt invalid');
    $wrongPurpose = $encrypter->encryptString(json_encode(['v' => 1, 'purpose' => 'protected_text', ...$context, 'response' => $receipt['response'], 'request_id' => $receipt['request_id']], JSON_THROW_ON_ERROR));
    expect(fn () => $codec->open($wrongPurpose, $context))->toThrow(WikiException::class, 'protected ocr receipt invalid');
    $stringVersion = $encrypter->encryptString(json_encode(['v' => '1', 'purpose' => 'protected_ocr_receipt', ...$context, 'response' => $receipt['response'], 'request_id' => $receipt['request_id']], JSON_THROW_ON_ERROR));
    expect(fn () => $codec->open($stringVersion, $context))->toThrow(WikiException::class, 'protected ocr receipt invalid');
});

it('rejects decrypted payloads that are not a complete envelope', function (): void {
    $codec = app(ProtectedOcrReceipt::class);
    $context = protectedOcrReceiptTestContext();
    $encrypter = app(Encrypter::class);
    expect(fn () => $codec->open($encrypter->encryptString('not an envelope'), $context))->toThrow(WikiException::class, 'protected ocr receipt invalid');
    expect(fn () => $codec->open($encrypter->encryptString('"not an object"'), $context))->toThrow(WikiException::class, 'protected ocr receipt invalid');
    $incomplete = $encrypter->encryptString(json_encode(['v' => 1, 'purpose' => 'protected_ocr_receipt'], JSON_THROW_ON_ERROR));
    expect(fn () => $codec->open($incomplete, $context))->toThrow(WikiException::class, 'protected ocr receipt invalid');
});

it('rejects non utf8 receipt content without leaking raw content', function (): void {
    $codec = app(ProtectedOcrReceipt::class);
    $receipt = protectedOcrReceiptTestReceipt();
    $receipt['response']['pages'][0]['markdown'] = "ordinary \xff bytes";
    $caught = null;
    try {
        $codec->seal($receipt, protectedOcrReceiptTestContext());
    } catch (WikiException $error) {
        $caught = $error;
    }
    expect($caught)->not->toBeNull()
        ->and($caught->errorCode)->toBe('protected_ocr_receipt_invalid')
        ->and($caught->getMessage())->not->toContain('ordinary');
});

it('rejects invalid context and receipt shapes without leaking raw content', function (): void {
    $codec = app(ProtectedOcrReceipt::class);
    $receipt = protectedOcrReceiptTestReceipt();
    $context = protectedOcrReceiptTestContext();
    $sealed = $codec->seal($receipt, $context);
    $emptyProject = $context;
    $emptyProject['project_id'] = '';
    $badSha = $context;
    $badSha['original_sha256'] = 'not-a-sha256';
    $stringRevision = $context;
    $stringRevision['revision'] = '3';
    $zeroRevision = $context;
    $zeroRevision['revision'] = 0;
    $newlineSha = $context;
    $newlineSha['original_sha256'] .= "\n";
    $missingAttempt = $context;
    unset($missingAttempt['attempt_id']);
    $extraContext = [...$context, 'purpose' => 'extra'];
    $emptyResponse = ['response' => [], 'request_id' => null];
    $emptyRequestId = ['response' => $receipt['response'], 'request_id' => ''];
    $extraReceipt = [...$receipt, 'extra' => 'extra'];
    $invalidSeals = [
        fn () => $codec->seal($receipt, $emptyProject),
        fn () => $codec->seal($receipt, $badSha),
        fn () => $codec->seal($receipt, $stringRevision),
        fn () => $codec->seal($receipt, $zeroRevision),
        fn () => $codec->seal($receipt, $newlineSha),
        fn () => $codec->seal($receipt, $missingAttempt),
        fn () => $codec->seal($receipt, $extraContext),
        fn () => $codec->seal($emptyResponse, $context),
        fn () => $codec->seal($emptyRequestId, $context),
        fn () => $codec->seal($extraReceipt, $context),
        fn () => $codec->open($sealed, $emptyProject),
        fn () => $codec->open($sealed, $badSha),
        fn () => $codec->open($sealed, $stringRevision),
    ];
    foreach ($invalidSeals as $invalidSeal) {
        try {
            $invalidSeal();
            $this->fail('An invalid shape was accepted');
        } catch (WikiException $error) {
            expect($error->errorCode)->toBe('protected_ocr_receipt_invalid')
                ->and($error->getMessage())->not->toContain('SYNTHETIC-SECRET-OCR-CONTENT-7f3a', 'synthetic-request-9c1e-secret');
        }
    }
});

it('round-trips a near-boundary synthetic receipt at a one mebibyte raw limit', function (): void {
    config(['wiki_conversion.provider_response_max_bytes' => 1048576]);
    $codec = app(ProtectedOcrReceipt::class);
    $receipt = protectedOcrReceiptTestReceipt();
    $receipt['response']['pages'][0]['markdown'] = str_repeat('x', 943718);
    $context = protectedOcrReceiptTestContext();
    $sealed = $codec->seal($receipt, $context);
    expect($sealed)->toBeString()->not->toBe('');
    $opened = $codec->open($sealed, $context);
    expect($opened)->toBe($receipt)
        ->and(strlen($opened['response']['pages'][0]['markdown']))->toBe(943718);
});

it('rejects envelopes with missing, extra and duplicate top-level keys', function (): void {
    $codec = app(ProtectedOcrReceipt::class);
    $context = protectedOcrReceiptTestContext();
    $receipt = protectedOcrReceiptTestReceipt(null);
    $encrypter = app(Encrypter::class);
    $base = ['v' => 1, 'purpose' => 'protected_ocr_receipt', ...$context, 'response' => $receipt['response'], 'request_id' => null];
    $missingRequestId = $base;
    unset($missingRequestId['request_id']);
    $extraField = [...$base, 'extra' => 'unexpected'];
    $missingRequestIdSealed = $encrypter->encryptString(json_encode($missingRequestId, JSON_THROW_ON_ERROR));
    $extraFieldSealed = $encrypter->encryptString(json_encode($extraField, JSON_THROW_ON_ERROR));
    $duplicateJson = str_replace('"request_id":null', '"request_id":null,"request_id":null', json_encode($base, JSON_THROW_ON_ERROR));
    $duplicateSealed = $encrypter->encryptString($duplicateJson);
    expect(fn () => $codec->open($missingRequestIdSealed, $context))->toThrow(WikiException::class, 'protected ocr receipt invalid');
    expect(fn () => $codec->open($extraFieldSealed, $context))->toThrow(WikiException::class, 'protected ocr receipt invalid');
    expect(fn () => $codec->open($duplicateSealed, $context))->toThrow(WikiException::class, 'protected ocr receipt invalid');
});
