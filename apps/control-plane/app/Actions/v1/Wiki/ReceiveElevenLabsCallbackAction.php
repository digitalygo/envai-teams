<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\ConversionMemory;
use App\Services\Wiki\Conversion\ElevenLabsCallbackService;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Lorisleiva\Actions\Concerns\AsAction;

final class ReceiveElevenLabsCallbackAction
{
    use AsAction;

    public function handle(string $rawBody, string $signature): array
    {
        return app(ElevenLabsCallbackService::class)->receive($rawBody, $signature);
    }

    public function asController(Request $request): JsonResponse
    {
        try {
            $limit = ConversionMemory::limit((int) config('wiki_conversion.callback_max_bytes', 8388608), 32);
            $stream = $request->getContent(true);
            $body = stream_get_contents($stream, $limit + 1);
            if ($body === false || strlen($body) > $limit) {
                throw new ConversionException('callback_body_too_large');
            }

            return response()->json($this->handle($body, (string) $request->header('ElevenLabs-Signature')));
        } catch (ConversionException $exception) {
            $status = match ($exception->reason) {
                'callback_signature_missing', 'callback_signature_invalid', 'callback_timestamp_invalid' => 401,
                'callback_body_too_large' => 413,
                'callback_result_conflict', 'provider_request_identity_conflict', 'provider_transcript_identity_conflict' => 409,
                default => $exception->recoverable ? 503 : 422,
            };

            return response()->json(['error' => ['code' => $exception->reason]], $status);
        }
    }
}
