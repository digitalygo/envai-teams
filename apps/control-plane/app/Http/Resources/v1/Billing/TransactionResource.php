<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Billing;

use App\Models\BillingTopup;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class TransactionResource extends JsonResource
{
    public function toArray(Request $request): array
    {
        $topup = $this->relationLoaded('topup') ? $this->topup : null;
        $data = [
            'id' => $this->id,
            'kind' => $this->kind,
            'amount' => $this->amount,
            'currency' => $this->currency,
            'status' => $topup instanceof BillingTopup ? $topup->status : 'posted',
            'created_at' => $this->created_at,
        ];

        if ($topup instanceof BillingTopup) {
            $data['credit_amount'] = $topup->credit_amount;
            $data['amount_paid'] = $topup->total_amount;
            $data['tax_amount'] = $topup->tax_amount;
        }

        return $data;
    }
}
