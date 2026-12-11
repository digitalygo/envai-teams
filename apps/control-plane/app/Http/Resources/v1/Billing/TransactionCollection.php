<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Billing;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class TransactionCollection extends ResourceCollection
{
    public $collects = TransactionResource::class;
}
