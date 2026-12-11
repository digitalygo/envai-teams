<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Models\AiInvocation;
use Carbon\CarbonImmutable;
use Illuminate\Support\Str;

trait BillingMedianFixtures
{
    protected function billingMedianTenant(): array
    {
        $company = $this->billingCompany();
        [$project, $apiKey, $workspace] = $this->billingProject($company);

        return [
            'company' => $company,
            'project' => $project,
            'api_key' => $apiKey,
            'workspace' => $workspace,
        ];
    }

    protected function billingMedianInvocation(array $tenant, string $model, array $options = []): AiInvocation
    {
        $status = (string) ($options['status'] ?? 'completed');
        $invocation = $this->billingInvocation($tenant['project'], $tenant['api_key'], $tenant['workspace'], 'turn_median_'.(string) Str::ulid(), [
            'requested_model' => $model,
            'provider' => (string) ($options['provider'] ?? 'openrouter'),
            'status' => $status,
            'finished_at' => in_array($status, ['completed', 'failed', 'cancelled'], true) ? now() : null,
        ]);

        foreach (($options['observations'] ?? [['amount' => null]]) as $observation) {
            $this->billingObservation(
                $invocation,
                $observation['amount'] ?? null,
                (string) ($observation['currency'] ?? 'USD'),
                (string) ($observation['provenance'] ?? 'provider_reported'),
                $observation['key'] ?? null,
                isset($observation['observed_at']) ? CarbonImmutable::parse($observation['observed_at']) : null,
            );
        }

        return $invocation;
    }

    protected function billingMedianSample(array $tenant, string $model, ?string $amount, array $options = []): AiInvocation
    {
        return $this->billingMedianInvocation($tenant, $model, [
            'status' => $options['status'] ?? 'completed',
            'provider' => $options['provider'] ?? 'openrouter',
            'observations' => [[
                'amount' => $amount,
                'currency' => $options['currency'] ?? 'USD',
                'provenance' => $options['provenance'] ?? 'provider_reported',
                'key' => $options['key'] ?? null,
                'observed_at' => $options['observed_at'] ?? null,
            ]],
        ]);
    }
}
