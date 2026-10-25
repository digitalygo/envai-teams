<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use Illuminate\Http\JsonResponse;
use RuntimeException;

final class WikiException extends RuntimeException
{
    public function __construct(public readonly string $errorCode, public readonly int $status = 409, string $message = '', public readonly array $headers = [])
    {
        parent::__construct($message ?: str_replace('_', ' ', $errorCode));
    }

    public function render(): JsonResponse
    {
        return response()->json(['error' => ['code' => $this->errorCode, 'type' => $this->errorCode, 'message' => $this->getMessage()]], $this->status, $this->headers);
    }
}
