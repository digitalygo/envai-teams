<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Completion;

use App\Models\AiUsageScope;
use App\Services\Wiki\UsageRecorder;
use App\Services\Wiki\WikiException;
use App\Support\ContractVersion;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;
use Illuminate\Support\Facades\DB;

final class CompletionResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        $scope = AiUsageScope::query()->where('origin_type', 'turn')->where('origin_id', $this->id)->first();
        if ($scope !== null && $scope->project_id !== null && ($scope->project_id !== $this->project_id || $scope->workspace_id !== $this->workspace_id || $scope->chat_id !== $this->chat_id)) {
            throw new WikiException('forbidden_scope', 403);
        }
        $usageCost = $scope === null ? null : app(UsageRecorder::class)->project('turn', $this->id);
        $costUsd = $this->cost_usd === null ? null : (float) $this->cost_usd;
        if ($scope !== null) {
            $costUsd = null;
            if ($usageCost['status'] === 'complete') {
                $totals = $usageCost['totals'];
                if ($usageCost['invocation_count'] === 0) {
                    $costUsd = 0.0;
                } elseif (count($totals) === 1 && $totals[0]['currency'] === 'USD') {
                    $costUsd = (float) $totals[0]['amount'];
                }
            }
        }
        $journal = DB::table('execution_turn_journal')->where('execution_kind', 'turn')->where('turn_id', $this->id)->where('project_id', $this->project_id)->where('workspace_id', $this->workspace_id)->where('chat_id', $this->chat_id)->where('team_id', $this->team_id)->whereIn('status', ['completed', 'failed', 'cancelled'])->first();
        $terminalSnapshot = $journal?->terminal_payload === null ? null : json_decode($journal->terminal_payload, true, 512, JSON_THROW_ON_ERROR);
        if ($terminalSnapshot !== null) {
            $terminalSnapshot['event_type'] = $journal->terminal_event_type;
        }

        $data = [
            'id' => $this->id,
            'project_id' => $this->project_id,
            'api_key_id' => $this->api_key_id,
            'workspace_id' => $this->workspace_id,
            'chat_id' => $this->chat_id,
            'team_id' => $this->team_id,
            'user_id' => $this->created_by_user_id,
            'model_orchestrator' => $this->model_orchestrator,
            'models_subagents' => $this->models_subagents,
            'started_at' => $this->started_at,
            'finished_at' => $this->finished_at,
            'duration_ms' => $this->duration_ms,
            'usage' => $this->usage,
            'cost_usd' => $costUsd,
            'terminal_snapshot' => $terminalSnapshot,
            'billing' => ['status' => 'inactive'],
            ...($usageCost === null ? [] : ['usage_cost' => $usageCost]),
            'status' => $this->status,
            'finish_reason' => $this->finish_reason,
            'content_hash' => $this->content_hash,
            'created_at' => $this->created_at,
            'updated_at' => $this->updated_at,
        ];
        if (ContractVersion::selected($request) === 2) {
            ContractVersion::assertNumericCosts(['cost_usd' => $costUsd, 'usage' => $this->usage]);
            unset($data['terminal_snapshot'], $data['billing'], $data['usage_cost']);
        }

        return $data;
    }
}
