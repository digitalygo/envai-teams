<?php

declare(strict_types=1);

namespace App\Actions\v1\UserTool;

use App\Http\Requests\v1\UserTool\DeleteUserToolRequest;
use App\Models\UserTool;
use Illuminate\Http\Response;
use Lorisleiva\Actions\Concerns\AsAction;

final class DeleteUserToolAction
{
    use AsAction;

    public function handle(UserTool $tool): void
    {
        $tool->delete();
    }

    public function asController(DeleteUserToolRequest $request, UserTool $tool): Response
    {
        $this->handle($tool);

        return response()->noContent();
    }
}
