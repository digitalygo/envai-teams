<?php

declare(strict_types=1);

use App\Models\AiInvocation;
use App\Models\AiUsageScope;
use App\Models\BillingNotice;
use App\Models\BillingReservation;
use App\Models\Chat;
use App\Models\Completion;
use App\Models\Team;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\BillingWalletService;
use Illuminate\Support\Facades\Route;
use Tests\Support\BillingFixtures;
use Tests\Support\BillingInternalFixtures;
use Tests\Support\BillingInternalRequests;

uses(BillingFixtures::class, BillingInternalFixtures::class, BillingInternalRequests::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

it('admits a valid project key without creating a fake turn or completion', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $team = Team::factory()->create(['project_id' => $project->getKey()]);
    $chat = Chat::factory()->create([
        'workspace_id' => $workspace->getKey(),
        'project_id' => $project->getKey(),
        'team_id' => $team->getKey(),
    ]);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));
    $before = [
        'invocations' => AiInvocation::query()->count(),
        'scopes' => AiUsageScope::query()->count(),
        'completions' => Completion::query()->count(),
        'reservations' => BillingReservation::query()->count(),
    ];
    $path = '/internal/v1/billing/admissions/check';

    $this->signedBillingPost($path, [
        'project_id' => $project->getKey(),
        'api_key_id' => $apiKey->getKey(),
        'workspace_id' => $workspace->getKey(),
        'chat_id' => $chat->getKey(),
    ])
        ->assertSuccessful()
        ->assertJsonPath('data.allowed', true);

    expect(AiInvocation::query()->count())->toBe($before['invocations'])
        ->and(AiUsageScope::query()->count())->toBe($before['scopes'])
        ->and(Completion::query()->count())->toBe($before['completions'])
        ->and(BillingReservation::query()->count())->toBe($before['reservations']);
});

it('persists a sanitized company notice on a 402 admission refusal', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $team = Team::factory()->create(['project_id' => $project->getKey()]);
    $chat = Chat::factory()->create([
        'workspace_id' => $workspace->getKey(),
        'project_id' => $project->getKey(),
        'team_id' => $team->getKey(),
    ]);
    $path = '/internal/v1/billing/admissions/check';

    $this->signedBillingPost($path, [
        'project_id' => $project->getKey(),
        'api_key_id' => $apiKey->getKey(),
        'workspace_id' => $workspace->getKey(),
        'chat_id' => $chat->getKey(),
    ])
        ->assertStatus(402)
        ->assertJsonPath('error.type', 'billing_error')
        ->assertJsonPath('error.code', 'billing_wallet_insufficient')
        ->assertJsonPath('error.details.notice.type', 'billing.credit_exhausted')
        ->assertJsonPath('error.details.notice.reason', 'credit_exhausted')
        ->assertJsonPath('error.details.notice.scope', 'company')
        ->assertJsonPath('error.details.notice.currency', 'EUR')
        ->assertJsonMissingPath('error.details.notice.available')
        ->assertJsonMissingPath('error.details.notice.amount');

    expect(BillingNotice::query()->count())->toBe(1)
        ->and(AiInvocation::query()->count())->toBe(0)
        ->and(AiUsageScope::query()->count())->toBe(0)
        ->and(Completion::query()->count())->toBe(0)
        ->and(BillingReservation::query()->count())->toBe(0);
});

it('maps financial review to a minimal company budget notice during admission', function (): void {
    $fixture = $this->billingInternalTurn();
    app(BillingWalletService::class)->requireFinancialReview(
        (string) $fixture['company']->getKey(),
        'financial_review_required',
    );

    $this->signedBillingPost('/internal/v1/billing/admissions/check', [
        'project_id' => $fixture['project']->getKey(),
        'api_key_id' => $fixture['api_key']->getKey(),
        'workspace_id' => $fixture['workspace']->getKey(),
        'chat_id' => $fixture['chat']->getKey(),
    ])
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_financial_review_required')
        ->assertJsonPath('error.details.notice.type', 'billing.credit_exhausted')
        ->assertJsonPath('error.details.notice.reason', 'financial_review_required')
        ->assertJsonPath('error.details.notice.scope', 'company')
        ->assertJsonMissingPath('error.details.notice.amount')
        ->assertJsonMissingPath('error.details.notice.remaining');

    expect(BillingNotice::query()->count())->toBe(1);
});

it('rejects a revoked key without converting the decision into a 402', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $team = Team::factory()->create(['project_id' => $project->getKey()]);
    $chat = Chat::factory()->create([
        'workspace_id' => $workspace->getKey(),
        'project_id' => $project->getKey(),
        'team_id' => $team->getKey(),
    ]);
    $apiKey->forceFill(['revoked_at' => now()])->save();

    $this->signedBillingPost('/internal/v1/billing/admissions/check', [
        'project_id' => $project->getKey(),
        'api_key_id' => $apiKey->getKey(),
        'workspace_id' => $workspace->getKey(),
        'chat_id' => $chat->getKey(),
    ])
        ->assertNotFound()
        ->assertJsonPath('error.type', 'billing_error')
        ->assertJsonPath('error.code', 'billing_api_key_not_found');
});

it('keeps the internal billing endpoints out of the public API', function (): void {
    expect(Route::has('billing.internal.admissions.check'))->toBeFalse();

    $this->postJson('/api/v1/internal/v1/billing/admissions/check', [])->assertNotFound();
});
