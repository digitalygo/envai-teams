<?php

declare(strict_types=1);

namespace App\Actions\v1\UserTool;

use App\Http\Requests\v1\UserTool\GetUserToolRequest;
use App\Http\Resources\v1\UserTool\UserToolResource;
use App\Models\UserTool;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetUserToolAction
{
    use AsAction;

    public function handle(UserTool $tool): UserTool
    {
        return $tool;
    }

    public function asController(GetUserToolRequest $request, UserTool $tool): UserToolResource
    {
        return new UserToolResource($this->handle($tool));
    }
}
