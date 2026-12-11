<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Billing;

use App\Services\Billing\Data\WalletSnapshot;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class WalletResource extends JsonResource
{
    public function toArray(Request $request): array
    {
        if ($this->resource instanceof WalletSnapshot) {
            return $this->resource->toArray();
        }

        return is_array($this->resource) ? $this->resource : [];
    }
}
