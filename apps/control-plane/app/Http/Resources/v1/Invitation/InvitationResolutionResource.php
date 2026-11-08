<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Invitation;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class InvitationResolutionResource extends JsonResource
{
    public function toArray(Request $request): array
    {
        return [
            'email' => $this->resource['email'],
            'account_exists' => $this->resource['account_exists'],
        ];
    }
}
