<?php

declare(strict_types=1);

namespace App\Actions\v1\ChatCron;

use App\Exceptions\CronApiException;
use App\Http\Requests\v1\ChatCron\ToolChatCronRequest;
use App\Http\Resources\v1\ChatCron\ChatCronResource;
use App\Models\AgentDefinition;
use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use App\Services\ChatCron\ChatCronCanceller;
use App\Services\ChatCron\ChatCronGuardService;
use App\Services\ChatCron\ChatCronSchedule;
use App\Services\ChatCron\Enums\ChatCronStatus;
use Carbon\CarbonImmutable;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;

final class ToolChatCronAction
{
    use AsAction;

    public function handle(
        Collection $data,
        ChatCronGuardService $guards,
        ChatCronCanceller $canceller,
    ): ChatCron|EloquentCollection {
        $args = $data->get('args');
        $userId = (string) $data->get('user_id');

        $user = User::query()->whereKey($userId)->first();
        $workspace = Workspace::query()
            ->whereKey($data->get('workspace_id'))
            ->where('user_id', $userId)
            ->first();
        $chat = Chat::query()
            ->whereKey($data->get('origin_chat_id'))
            ->where('workspace_id', $data->get('workspace_id'))
            ->where('user_id', $userId)
            ->first();
        $agent = AgentDefinition::query()
            ->whereKey($data->get('agent_id'))
            ->where('user_id', $userId)
            ->first();
        $team = $chat?->team_id !== null
            ? Team::query()->whereKey($chat->team_id)->where('user_id', $userId)->first()
            : null;

        if ($user === null || $workspace === null || $chat === null || $agent === null || $team === null) {
            throw CronApiException::scopeDenied();
        }

        if (! $this->actorBelongsToTeam($agent, $team) || ! $this->toolEnabled($agent)) {
            throw CronApiException::scopeDenied();
        }

        return match ($args['action']) {
            'create' => $this->create($data->all(), $user, $workspace, $chat, $guards),
            'cancel' => $this->cancel($args, $user, $workspace, $chat, $canceller),
            default => $this->list($user, $workspace, $chat),
        };
    }

    public function asController(
        ToolChatCronRequest $request,
        ChatCronGuardService $guards,
        ChatCronCanceller $canceller,
    ): JsonResponse {
        $result = $this->handle(collect($request->validated()), $guards, $canceller);

        $data = $result instanceof EloquentCollection
            ? ChatCronResource::collection($result)->resolve()
            : (new ChatCronResource($result))->resolve();

        return response()->json(['data' => $data], 200, [], JSON_UNESCAPED_UNICODE);
    }

    private function actorBelongsToTeam(AgentDefinition $agent, Team $team): bool
    {
        if ($team->orchestrator_id === $agent->getKey()) {
            return true;
        }

        return $team->members()->whereKey($agent->getKey())->exists();
    }

    private function toolEnabled(AgentDefinition $agent): bool
    {
        $names = collect($agent->tools_enabled ?? [])
            ->pluck('name')
            ->filter(static fn (mixed $name): bool => is_string($name))
            ->all();

        if (! in_array('cron', $names, true)) {
            return false;
        }

        return ($agent->permissions['cron'] ?? null) !== false;
    }

    private function create(
        array $data,
        User $user,
        Workspace $workspace,
        Chat $chat,
        ChatCronGuardService $guards,
    ): ChatCron {
        $args = $data['args'];

        return DB::transaction(function () use ($data, $args, $user, $workspace, $chat, $guards): ChatCron {
            DB::table('workspaces')->where('id', $workspace->getKey())->lockForUpdate()->first();
            DB::table('chats')->where('id', $chat->getKey())->lockForUpdate()->first();

            $existing = ChatCron::query()
                ->where('origin_chat_id', $chat->getKey())
                ->where('turn_id', $data['turn_id'])
                ->where('call_id', $data['call_id'])
                ->first();

            if ($existing !== null) {
                if (! $this->matchesPayload($existing, $args)) {
                    throw CronApiException::conflict('cron_call_conflict');
                }

                return $existing;
            }

            $schedule = ChatCronSchedule::create([
                'interval_minutes' => $args['interval_minutes'] ?? null,
                'daily_at' => $args['daily_at'] ?? null,
                'timezone' => $args['timezone'] ?? null,
                'start_at' => $args['start_at'] ?? null,
                'repeat_count' => $args['repeat_count'] ?? null,
                'until' => $args['until'] ?? null,
            ], CarbonImmutable::now()->utc());

            $cron = new ChatCron([
                ...$schedule->cronAttributes(),
                'mode' => $args['target_mode'] ?? 'same_chat',
                'prompt' => $args['prompt'],
                'turn_id' => $data['turn_id'],
                'call_id' => $data['call_id'],
            ]);
            $cron->user_id = $user->getKey();
            $cron->workspace_id = $workspace->getKey();
            $cron->origin_chat_id = $chat->getKey();
            $cron->team_id = (string) $chat->team_id;
            $cron->save();

            $guards->protect($cron);

            return $cron;
        });
    }

    private function list(User $user, Workspace $workspace, Chat $chat): EloquentCollection
    {
        return ChatCron::query()
            ->where('user_id', $user->getKey())
            ->where('workspace_id', $workspace->getKey())
            ->where('origin_chat_id', $chat->getKey())
            ->where('status', '!=', ChatCronStatus::Cancelled->value)
            ->orderBy('created_at')
            ->orderBy('id')
            ->get();
    }

    private function cancel(
        array $args,
        User $user,
        Workspace $workspace,
        Chat $chat,
        ChatCronCanceller $canceller,
    ): ChatCron {
        $cron = ChatCron::query()
            ->whereKey($args['cron_id'])
            ->where('user_id', $user->getKey())
            ->where('workspace_id', $workspace->getKey())
            ->where('origin_chat_id', $chat->getKey())
            ->first();

        if ($cron === null) {
            throw CronApiException::notFound();
        }

        return $canceller->cancel($cron);
    }

    private function matchesPayload(ChatCron $cron, array $args): bool
    {
        if ($cron->prompt !== $args['prompt']) {
            return false;
        }

        if ($cron->mode->value !== ($args['target_mode'] ?? 'same_chat')) {
            return false;
        }

        if ($cron->interval_minutes !== ($args['interval_minutes'] ?? null)) {
            return false;
        }

        if ($cron->daily_at !== ($args['daily_at'] ?? null)) {
            return false;
        }

        if ($cron->timezone !== ($args['timezone'] ?? null)) {
            return false;
        }

        if ($cron->repeat_count !== ($args['repeat_count'] ?? null)) {
            return false;
        }

        return $this->sameInstant($cron->start_at, $args['start_at'] ?? null)
            && $this->sameInstant($cron->until, $args['until'] ?? null);
    }

    private function sameInstant(?CarbonImmutable $stored, mixed $incoming): bool
    {
        if ($stored === null) {
            return $incoming === null;
        }

        return $incoming !== null && $stored->utc()->getTimestamp() === CarbonImmutable::parse($incoming)->utc()->getTimestamp();
    }
}
