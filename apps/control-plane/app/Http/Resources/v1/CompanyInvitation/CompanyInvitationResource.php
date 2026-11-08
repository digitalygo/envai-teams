<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\CompanyInvitation;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class CompanyInvitationResource extends JsonResource
{
    public function toArray(Request $request): array
    {
        return [
            'id' => $this->id,
            'company_id' => $this->company_id,
            'email' => $this->email,
            'role' => $this->role->value,
            'status' => $this->status->value,
            'expires_at' => $this->expires_at,
            'accepted_user_id' => $this->accepted_user_id,
            'accepted_at' => $this->accepted_at,
            'invited_by_user_id' => $this->invited_by_user_id,
            'created_at' => $this->created_at,
            'updated_at' => $this->updated_at,
        ];
    }
}
