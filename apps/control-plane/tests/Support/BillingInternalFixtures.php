<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Models\AiUsageScope;
use App\Models\Chat;
use App\Models\LlmModel;
use App\Models\Team;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\ModelCostMedianService;
use Brick\Math\BigDecimal;
use Brick\Math\RoundingMode;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

trait BillingInternalFixtures
{
    protected function billingInternalWikiAttempt(array $pricing = ['prompt' => '0.000001', 'completion' => '0.000002', 'request' => '0.001']): array
    {
        $tenant = WikiFixtures::tenant();
        $company = $tenant['company'];
        $project = $tenant['project'];
        $apiKey = $tenant['key'];
        $workspace = $tenant['workspace'];
        $operation = WikiFixtures::operation($workspace, 'inbox');
        $source = WikiFixtures::source($workspace);
        $operationFile = WikiFixtures::assign($operation, $source);
        $attemptId = 'wfa_'.(string) Str::ulid();
        $attemptFence = 3;
        DB::table('wiki_operation_files')->where('id', $operationFile->getKey())->update([
            'active_attempt_id' => $attemptId,
            'attempt_fence' => $attemptFence,
        ]);
        DB::table('wiki_file_attempts')->insert([
            'id' => $attemptId,
            'operation_id' => $operation->getKey(),
            'file_id' => $source->getKey(),
            'phase' => $operation->phase,
            'model' => 'openrouter/test',
            'fence' => $attemptFence,
            'status' => 'running',
            'lease_expires_at' => now()->addMinutes(5),
            'created_at' => now(),
            'updated_at' => now(),
        ]);
        $model = LlmModel::factory()->create([
            'id' => 'openrouter/'.(string) Str::ulid(),
            'provider' => 'openrouter',
            'context_length' => 1000,
            'max_completion_tokens' => 100,
            'pricing' => $pricing,
        ]);
        DB::table('wiki_file_attempts')->where('id', $attemptId)->update(['model' => $model->getKey()]);
        $invocation = $this->billingInvocation($project, $apiKey, $workspace, (string) $operation->getKey(), [
            'attempt_id' => $attemptId,
            'origin_type' => 'wiki_operation',
            'origin_id' => $operation->getKey(),
            'phase' => $operation->phase,
            'purpose' => 'wiki_classify',
            'provider' => 'openrouter',
            'provider_account' => 'default',
            'requested_model' => $model->getKey(),
            'owner_token' => 'owner_'.(string) Str::ulid(),
        ]);
        app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));

        return [
            'company' => $company,
            'project' => $project,
            'api_key' => $apiKey,
            'workspace' => $workspace,
            'operation' => $operation,
            'operation_file' => $operationFile,
            'source' => $source,
            'file_attempt_id' => $attemptId,
            'invocation' => $invocation,
            'payload' => [
                'invocation_id' => $invocation->getKey(),
                'owner_token' => $invocation->owner_token,
                'project_id' => $project->getKey(),
                'api_key_id' => $apiKey->getKey(),
                'workspace_id' => $workspace->getKey(),
                'origin_type' => 'wiki_operation',
                'origin_id' => $operation->getKey(),
                'claim_token' => $operation->claim_token,
                'claim_fence' => $operation->fence,
                'purpose' => $invocation->purpose,
                'operation' => $invocation->phase,
            ],
        ];
    }

    protected function billingQuoteContract(): array
    {
        $path = dirname(base_path(), 2).'/packages/contracts/billing-quote.json';
        $contract = json_decode(file_get_contents($path) ?: 'null', true, flags: JSON_THROW_ON_ERROR);

        if (! is_array($contract)) {
            throw new \RuntimeException('The shared billing quote contract must contain a JSON object.');
        }

        return $contract;
    }

    protected function billingInternalLlmFixture(
        string $name,
        mixed $pricing = ['prompt' => '0.000001', 'completion' => '0.000002', 'request' => '0.001'],
        array $modelOverrides = [],
        bool $seedMedian = false,
    ): array {
        return $this->billingInternalTurn(
            $pricing,
            modelOverrides: [
                'id' => 'openrouter/'.$name.'-'.(string) Str::ulid(),
                ...$modelOverrides,
            ],
            seedMedian: $seedMedian,
        );
    }

    protected function billingInternalTurn(
        mixed $pricing = ['prompt' => '0.000001', 'completion' => '0.000002', 'request' => '0.001'],
        bool $fund = true,
        array $modelOverrides = [],
        string $invocationProvider = 'openrouter',
        bool $seedMedian = true,
    ): array {
        $company = $this->billingCompany();
        [$project, $apiKey, $workspace] = $this->billingProject($company);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $team->getKey(),
        ]);
        $turnId = 'turn_'.(string) Str::ulid();
        $claimToken = 'claim_'.(string) Str::ulid();
        $model = LlmModel::factory()->create([
            'id' => 'openrouter/'.(string) Str::ulid(),
            'provider' => 'openrouter',
            'context_length' => 1000,
            'max_completion_tokens' => 100,
            'pricing' => $pricing,
            ...$modelOverrides,
        ]);
        $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId, [
            'purpose' => 'orchestrator',
            'provider' => $invocationProvider,
            'provider_account' => 'default',
            'requested_model' => $model->getKey(),
            'owner_token' => 'owner_'.(string) Str::ulid(),
        ]);

        if ($seedMedian) {
            $this->seedBillingMedianCache($model);
        }

        AiUsageScope::query()->create([
            'project_id' => $project->getKey(),
            'api_key_id' => $apiKey->getKey(),
            'actor_user_id' => null,
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'origin_type' => 'turn',
            'origin_id' => $turnId,
            'status' => 'open',
        ]);

        DB::table('execution_turn_journal')->insert([
            'turn_id' => $turnId,
            'project_id' => $project->getKey(),
            'api_key_id' => $apiKey->getKey(),
            'actor_user_id' => null,
            'chat_id' => $chat->getKey(),
            'workspace_id' => $workspace->getKey(),
            'team_id' => $team->getKey(),
            'status' => 'running',
            'claim_token' => $claimToken,
            'fence' => 2,
            'lease_expires_at' => now()->addMinutes(5),
            'started_at' => now(),
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        if ($fund) {
            app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));
        }

        return [
            'company' => $company,
            'project' => $project,
            'api_key' => $apiKey,
            'workspace' => $workspace,
            'team' => $team,
            'chat' => $chat,
            'turn_id' => $turnId,
            'claim_token' => $claimToken,
            'model' => $model,
            'invocation' => $invocation,
            'payload' => [
                'invocation_id' => $invocation->getKey(),
                'owner_token' => $invocation->owner_token,
                'project_id' => $project->getKey(),
                'api_key_id' => $apiKey->getKey(),
                'workspace_id' => $workspace->getKey(),
                'chat_id' => $chat->getKey(),
                'origin_type' => 'turn',
                'origin_id' => $turnId,
                'claim_token' => $claimToken,
                'claim_fence' => 2,
                'purpose' => 'orchestrator',
            ],
        ];
    }

    private function seedBillingMedianCache(LlmModel $model): void
    {
        $amount = $this->billingMedianSampleAmount($model);

        if ($amount === null) {
            return;
        }

        $service = app(ModelCostMedianService::class);
        $store = Cache::store('array');
        $payload = $store->get($service->cacheKey());
        $medians = is_array($payload) && is_array($payload['medians'] ?? null) ? $payload['medians'] : [];
        $medians[$model->getKey()] = $amount;
        $expiresAt = now()->addHours(max(1, (int) config('billing.estimation.cache_ttl_hours', 6)));

        $store->put($service->cacheKey(), [
            'version' => (int) config('billing.estimation.cache_version', 1),
            'computed_at' => now()->toIso8601String(),
            'expires_at' => $expiresAt->toIso8601String(),
            'medians' => $medians,
        ], $expiresAt);
    }

    private function billingMedianSampleAmount(LlmModel $model): ?string
    {
        $contextLength = $model->context_length;
        $completionLimit = $model->max_completion_tokens;
        $pricing = $model->pricing;

        if (! is_int($contextLength) || $contextLength < 1
            || ! is_int($completionLimit) || $completionLimit < 1
            || ! is_array($pricing)) {
            return null;
        }

        $prompt = $pricing['prompt'] ?? null;
        $completion = $pricing['completion'] ?? null;
        $request = $pricing['request'] ?? '0';

        foreach ([$prompt, $completion, $request] as $rate) {
            if (! is_string($rate) || preg_match('/^(?:0|[1-9][0-9]{0,17})(?:\.[0-9]{1,12})?$/D', $rate) !== 1) {
                return null;
            }
        }

        try {
            $total = BigDecimal::of($prompt)
                ->multipliedBy((string) $contextLength)
                ->plus(BigDecimal::of($completion)->multipliedBy((string) min($completionLimit, $contextLength)))
                ->plus(BigDecimal::of($request))
                ->toScale(12, RoundingMode::Unnecessary);
        } catch (\Throwable) {
            return null;
        }

        return $total->isPositive() ? (string) $total : '0.000000000001';
    }
}
