<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\CompanyInvitation;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class CompanyInvitationCollection extends ResourceCollection
{
    public $collects = CompanyInvitationResource::class;
}
