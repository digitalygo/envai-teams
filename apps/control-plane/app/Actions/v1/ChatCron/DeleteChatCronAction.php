<?php

declare(strict_types=1);

namespace App\Actions\v1\ChatCron;

use App\Http\Requests\v1\ChatCron\DeleteChatCronRequest;
use App\Models\ChatCron;
use App\Models\Workspace;
use App\Services\ChatCron\ChatCronCanceller;
use Illuminate\Http\Response;
use Lorisleiva\Actions\Concerns\AsAction;

final class DeleteChatCronAction
{
    use AsAction;

    public function handle(ChatCron $cron, ChatCronCanceller $canceller): void
    {
        $canceller->cancel($cron);
    }

    public function asController(DeleteChatCronRequest $request, Workspace $workspace, ChatCron $cron, ChatCronCanceller $canceller): Response
    {
        $this->handle($cron, $canceller);

        return response()->noContent();
    }
}
