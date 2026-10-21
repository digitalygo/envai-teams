<?php

declare(strict_types=1);

namespace App\Actions\v1\ProjectTool;

use App\Http\Requests\v1\ProjectTool\DeleteProjectToolRequest;
use App\Models\ProjectTool;
use Illuminate\Http\Response;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;

final class DeleteProjectToolAction
{
    use AsAction;

    public function handle(ProjectTool $tool): void
    {
        DB::transaction(function () use ($tool): void {
            $live = ProjectTool::query()
                ->whereKey($tool->getKey())
                ->whereNull('deleted_at')
                ->lockForUpdate()
                ->firstOrFail();

            $live->forceFill([
                'name' => 'deleted-'.$live->getKey(),
                'description' => null,
                'parameters' => [],
            ])->save();

            $live->delete();
        });
    }

    public function asController(DeleteProjectToolRequest $request, ProjectTool $tool): Response
    {
        $this->handle($tool);

        return response()->noContent();
    }
}
