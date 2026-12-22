<?php

declare(strict_types=1);

namespace App\Services\ChatAttachments;

use App\Services\Wiki\Conversion\ConversionMemory;
use App\Services\Wiki\WikiException;
use Illuminate\Contracts\Encryption\Encrypter;

final class ProtectedOcrReceipt
{
    private const VERSION = 1;

    private const PURPOSE = 'protected_ocr_receipt';

    private const JSON_DEPTH = 64;

    public function __construct(private readonly Encrypter $encrypter) {}

    public function seal(#[\SensitiveParameter] array $receipt, #[\SensitiveParameter] array $context): string
    {
        $rawLimit = $this->rawLimit();
        $sealedLimit = $this->sealedLimit($rawLimit);
        $scope = $this->boundContext($context);
        $carry = $this->boundReceipt($receipt);
        try {
            $plain = $this->encodeEnvelope($scope, $carry);
        } catch (\Throwable) {
            throw $this->invalid();
        }
        if (! is_string($plain) || strlen($plain) > $rawLimit) {
            throw $this->invalid();
        }
        try {
            $sealed = $this->encrypter->encryptString($plain);
        } catch (\Throwable) {
            throw $this->invalid();
        }
        if ($sealed === '' || strlen($sealed) > $sealedLimit) {
            throw $this->invalid();
        }

        return $sealed;
    }

    public function open(#[\SensitiveParameter] string $sealed, #[\SensitiveParameter] array $context): array
    {
        $rawLimit = $this->rawLimit();
        $sealedLimit = $this->sealedLimit($rawLimit);
        $scope = $this->boundContext($context);
        if ($sealed === '' || strlen($sealed) > $sealedLimit) {
            throw $this->invalid();
        }
        try {
            $plain = $this->encrypter->decryptString($sealed);
        } catch (\Throwable) {
            throw $this->invalid();
        }
        if (! is_string($plain) || strlen($plain) > $rawLimit) {
            throw $this->invalid();
        }
        try {
            $payload = json_decode($plain, true, self::JSON_DEPTH, JSON_THROW_ON_ERROR);
        } catch (\Throwable) {
            throw $this->invalid();
        }
        if (! is_array($payload)) {
            throw $this->invalid();
        }
        $expectedKeys = ['v', 'purpose', 'project_id', 'workspace_id', 'chat_id', 'input_id', 'attachment_id', 'revision', 'original_sha256', 'attempt_id', 'response', 'request_id'];
        if (count($payload) !== count($expectedKeys)) {
            throw $this->invalid();
        }
        foreach ($expectedKeys as $key) {
            if (! array_key_exists($key, $payload)) {
                throw $this->invalid();
            }
        }
        if ($payload['v'] !== self::VERSION) {
            throw $this->invalid();
        }
        $purpose = $payload['purpose'] ?? null;
        if (! is_string($purpose) || ! hash_equals(self::PURPOSE, $purpose)) {
            throw $this->invalid();
        }
        $envelopeScope = [];
        foreach (['project_id', 'workspace_id', 'chat_id', 'input_id', 'attachment_id', 'attempt_id'] as $key) {
            $envelopeScope[$key] = $payload[$key] ?? null;
        }
        $envelopeScope['revision'] = $payload['revision'] ?? null;
        $envelopeScope['original_sha256'] = $payload['original_sha256'] ?? null;
        $validatedScope = $this->boundContext($envelopeScope);
        foreach (['project_id', 'workspace_id', 'chat_id', 'input_id', 'attachment_id', 'attempt_id', 'original_sha256'] as $key) {
            if (! hash_equals($scope[$key], $validatedScope[$key])) {
                throw $this->invalid();
            }
        }
        if ($validatedScope['revision'] !== $scope['revision']) {
            throw $this->invalid();
        }
        $validatedReceipt = $this->boundReceipt(['response' => $payload['response'], 'request_id' => $payload['request_id']]);
        try {
            $canonical = $this->encodeEnvelope($validatedScope, $validatedReceipt);
        } catch (\Throwable) {
            throw $this->invalid();
        }
        if (! hash_equals($plain, $canonical)) {
            throw $this->invalid();
        }

        return $validatedReceipt;
    }

    private function boundContext(#[\SensitiveParameter] array $context): array
    {
        if (count($context) !== 8) {
            throw $this->invalid();
        }
        foreach (['project_id', 'workspace_id', 'chat_id', 'input_id', 'attachment_id', 'revision', 'original_sha256', 'attempt_id'] as $key) {
            if (! array_key_exists($key, $context)) {
                throw $this->invalid();
            }
        }
        foreach (['project_id', 'workspace_id', 'chat_id', 'input_id', 'attachment_id', 'attempt_id'] as $key) {
            if (! $this->boundedId($context[$key])) {
                throw $this->invalid();
            }
        }
        if (! is_int($context['revision']) || $context['revision'] < 1) {
            throw $this->invalid();
        }
        $sha = $context['original_sha256'];
        if (! is_string($sha) || preg_match('/^[0-9a-f]{64}$/D', $sha) !== 1) {
            throw $this->invalid();
        }

        return [
            'project_id' => $context['project_id'],
            'workspace_id' => $context['workspace_id'],
            'chat_id' => $context['chat_id'],
            'input_id' => $context['input_id'],
            'attachment_id' => $context['attachment_id'],
            'revision' => $context['revision'],
            'original_sha256' => $context['original_sha256'],
            'attempt_id' => $context['attempt_id'],
        ];
    }

    private function boundReceipt(#[\SensitiveParameter] array $receipt): array
    {
        if (count($receipt) !== 2 || ! array_key_exists('response', $receipt) || ! array_key_exists('request_id', $receipt)) {
            throw $this->invalid();
        }
        $response = $receipt['response'];
        if (! is_array($response) || $response === []) {
            throw $this->invalid();
        }
        $requestId = $receipt['request_id'];
        if ($requestId !== null && (! is_string($requestId) || $requestId === '' || strlen($requestId) > 255 || str_contains($requestId, "\0"))) {
            throw $this->invalid();
        }

        return ['response' => $response, 'request_id' => $requestId];
    }

    private function boundedId(#[\SensitiveParameter] mixed $value): bool
    {
        return is_string($value) && $value !== '' && strlen($value) <= 128 && trim($value) === $value && ! str_contains($value, "\0");
    }

    private function rawLimit(): int
    {
        return ConversionMemory::limit((int) config('wiki_conversion.provider_response_max_bytes', 8388608), 32);
    }

    private function sealedLimit(int $rawLimit): int
    {
        $padded = (intdiv($rawLimit, 16) + 1) * 16;
        $inner = 4 * intdiv($padded + 2, 3);
        $payload = $inner + 512;

        return 4 * intdiv($payload + 2, 3);
    }

    private function encodeEnvelope(#[\SensitiveParameter] array $scope, #[\SensitiveParameter] array $receipt): string
    {
        $envelope = ['v' => self::VERSION, 'purpose' => self::PURPOSE, ...$scope, ...$receipt];

        return json_encode($envelope, JSON_THROW_ON_ERROR | JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES | JSON_PRESERVE_ZERO_FRACTION, self::JSON_DEPTH);
    }

    private function invalid(): WikiException
    {
        return new WikiException('protected_ocr_receipt_invalid', 503);
    }
}
