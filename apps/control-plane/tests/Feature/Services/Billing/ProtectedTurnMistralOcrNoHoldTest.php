<?php

declare(strict_types=1);

require_once __DIR__.'/../../../Support/ChatAttachmentFixtures.php';

use App\Models\AiInvocation;
use App\Models\BillingReservation;
use App\Models\BillingWallet;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSource;
use App\Services\ChatAttachments\MessagePreparation;
use App\Services\ChatAttachments\ProtectedOcrAttemptService;
use App\Services\ChatAttachments\ProtectedOcrInputPreparer;
use App\Services\ChatAttachments\ProtectedOcrProviderInput;
use App\Services\Wiki\Conversion\ConversionCostEvidence;
use App\Services\Wiki\UsageRecorder;
use App\Services\Wiki\WikiException;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Str;
use Tests\Support\BillingFixtures;
use Tests\Support\WikiFixtures;

uses(BillingFixtures::class);

function protectedTurnOcrTariff(array $overrides = []): array
{
    return array_merge([
        'id' => 'mistral-ocr-4-1-pages',
        'version' => 'ocr41-standard-2026-11-v1',
        'provider_account' => 'test-account',
        'model' => 'mistral-ocr-4-1',
        'unit' => 'pages_processed',
        'currency' => 'USD',
        'unit_price' => '0.004',
        'minimum_units' => '1',
        'rounding_step' => '1',
    ], $overrides);
}

function protectedTurnOcrEnable(array $tariffOverrides = []): void
{
    config()->set('billing.enabled', true);
    config()->set('wiki_conversion.mistral.api_key', 'test-api-key');
    config()->set('wiki_conversion.mistral.account_id', 'test-account');
    config()->set('wiki_conversion.mistral.tariff', protectedTurnOcrTariff($tariffOverrides));
    config()->set('chat_attachments.protected_text_enabled', true);
    Http::preventStrayRequests();
}

function protectedTurnOcrFixture($test, string $key, ?string $turnKeyId = null, bool $prepareArtifact = true): array
{
    $turnKeyId ??= $test->key->id;
    $source = uploadProtectedChatAttachment($test, 'turn-ocr-source-'.$key, protectedPdfContents([['text' => 'Synthetic turn OCR source']]));
    $prepared = app(MessagePreparation::class)->prepare([
        'project_id' => $test->project->id,
        'api_key_id' => $turnKeyId,
        'workspace_id' => $test->workspace->id,
        'chat_id' => $test->chat->id,
        'message' => 'Summarize the protected file',
        'attachment_ids' => [$source->id],
        'idempotency_key' => $key,
        'anonymize' => true,
    ]);
    $row = DB::table('chat_message_inputs')->where('id', $prepared['input_id'])->firstOrFail();
    $manifest = json_decode((string) $row->manifest, true, 64, JSON_THROW_ON_ERROR);
    foreach ($manifest as $index => $entry) {
        if (is_array($entry) && ($entry['mode'] ?? null) === 'protected_text') {
            $manifest[$index]['mode'] = ProtectedOcrAttemptService::MODE_OCR_TEXT;
        }
    }
    DB::table('chat_message_inputs')->where('id', $prepared['input_id'])->update(['manifest' => json_encode($manifest, JSON_THROW_ON_ERROR), 'accepted_at' => now(), 'updated_at' => now()]);
    $binding = cronRunningTurn($test->workspace, $test->chat, $turnKeyId, $prepared['turn_id']);
    DB::table('execution_turn_journal')->where('turn_id', $prepared['turn_id'])->update(['completion_payload' => json_encode(['anonymize' => true], JSON_THROW_ON_ERROR), 'lease_expires_at' => now()->addMinutes(2)]);
    $fresh = DB::table('chat_message_inputs')->where('id', $prepared['input_id'])->firstOrFail();
    $entry = json_decode((string) $fresh->manifest, true, 64, JSON_THROW_ON_ERROR)[0];

    $fixture = [
        'source' => $source,
        'prepared' => $fresh,
        'manifest' => $entry,
        'binding' => $binding,
        'proof' => [
            'project_id' => $test->project->id,
            'api_key_id' => $turnKeyId,
            'workspace_id' => $test->workspace->id,
            'chat_id' => $test->chat->id,
            'input_id' => $fresh->id,
            'attachment_id' => $entry['attachment_id'],
            'revision' => (int) $entry['revision'],
            'original_sha256' => $entry['sha256'],
            'original_bytes' => (int) $entry['bytes'],
            'turn_id' => $fresh->turn_id,
            'claim_token' => $binding['claim_token'],
            'fence' => (int) $binding['fence'],
        ],
    ];
    if ($prepareArtifact) {
        $service = app(ProtectedOcrAttemptService::class);
        $attempt = $service->reserve($fixture['proof']);
        $service->prepareProviderArtifact(protectedTurnOcrSubmission($test, $fixture['proof'], $attempt['attempt_id']), app(ProtectedOcrInputPreparer::class), app(ProtectedOcrProviderInput::class));
    }

    return $fixture;
}

function protectedTurnOcrSubmission($test, array $proof, string $attemptId): array
{
    return [
        'project_id' => $test->project->id,
        'api_key_id' => $proof['api_key_id'],
        'workspace_id' => $test->workspace->id,
        'chat_id' => $test->chat->id,
        'attempt_id' => $attemptId,
        'turn_id' => $proof['turn_id'],
        'claim_token' => $proof['claim_token'],
        'fence' => $proof['fence'],
    ];
}

function protectedTurnOcrDedicatedBinding($test, array $proof, string $attemptId, callable $createInvocation): array
{
    $artifact = DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->firstOrFail();
    $invocation = $createInvocation([
        'provider' => 'mistral',
        'purpose' => 'ocr',
        'provider_account' => 'test-account',
        'requested_model' => 'mistral-ocr-4-1',
        'attempt_id' => $attemptId,
        'logical_request_id' => $attemptId,
        'owner_token' => $proof['claim_token'],
        'status' => 'prepared',
        'usage' => [],
        'metadata' => ['tariff' => protectedTurnOcrTariff(), 'protected_ocr' => ['attempt_id' => $attemptId, 'input_id' => $proof['input_id'], 'attachment_id' => $proof['attachment_id'], 'revision' => $proof['revision'], 'original_sha256' => $proof['original_sha256'], 'original_bytes' => $proof['original_bytes'], 'source_format' => 'pdf', 'prepared_kind' => 'direct', 'prepared_sha256' => $artifact->prepared_sha256, 'prepared_bytes' => (int) $artifact->prepared_bytes, 'prepared_pages' => (int) $artifact->prepared_pages]],
    ]);
    $context = new ReservationContext(
        (string) $test->project->company_id,
        (string) $test->project->getKey(),
        (string) $test->key->getKey(),
        (string) $test->workspace->getKey(),
        (string) $test->chat->getKey(),
        $proof['turn_id'],
        'turn',
        $proof['turn_id'],
    );
    $source = new ReservationSource('ai_invocation', (string) $invocation->getKey(), $proof['claim_token'], $proof['claim_token'], $proof['fence']);

    return [$invocation, $context, $source];
}

beforeEach(function (): void {
    $queue = Queue::getFacadeRoot();
    setupChatAttachments($this);
    Queue::swap($queue);
    protectedTurnOcrEnable();
});

it('admits PDF turn OCR with exact zero hold and frozen tariff in the submission transaction', function (): void {
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
    $fixture = protectedTurnOcrFixture($this, 'turn-ocr-admit-message');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $submitted = $service->markSubmitted(protectedTurnOcrSubmission($this, $fixture['proof'], $attempt['attempt_id']));

    expect($submitted['status'])->toBe(ProtectedOcrAttemptService::STATUS_SUBMITTED);

    $reservation = BillingReservation::query()->where('invocation_id', DB::table('ai_invocations')->where('attempt_id', $attempt['attempt_id'])->value('id'))->firstOrFail();
    $invocation = AiInvocation::query()->whereKey($reservation->invocation_id)->firstOrFail();
    $wallet = BillingWallet::query()->where('company_id', $this->project->company_id)->firstOrFail();

    expect($reservation->max_amount)->toBe('0.000000000000')
        ->and($reservation->admission_mode)->toBe(BillingReservation::ADMISSION_MODE_MISTRAL_OCR_NO_HOLD)
        ->and($reservation->status)->toBe(BillingReservation::STATUS_HELD)
        ->and($reservation->origin_type)->toBe('turn')
        ->and($reservation->origin_id)->toBe($fixture['proof']['turn_id'])
        ->and($reservation->turn_id)->toBe($fixture['proof']['turn_id'])
        ->and($reservation->chat_id)->toBe($this->chat->id)
        ->and($reservation->workspace_id)->toBe($this->workspace->id)
        ->and($reservation->api_key_id)->toBe($this->key->id)
        ->and($invocation->status)->toBe('submitting')
        ->and($invocation->provider)->toBe('mistral')
        ->and($invocation->purpose)->toBe('ocr')
        ->and($invocation->origin_type)->toBe('turn')
        ->and($invocation->attempt_id)->toBe($attempt['attempt_id'])
        ->and($invocation->logical_request_id)->toBe($attempt['attempt_id'])
        ->and($invocation->metadata['tariff']['unit_price'])->toBe('0.004')
        ->and($invocation->metadata['protected_ocr']['source_format'])->toBe('pdf')
        ->and($invocation->metadata['protected_ocr']['prepared_kind'])->toBe('direct')
        ->and($wallet->balance_amount)->toBe('1.000000000000')
        ->and($wallet->reserved_amount)->toBe('0.000000000000')
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('receipt_sealed'))->toBeNull();

    Http::assertNothingSent();
});

it('charges the initiating turn key and not the distinct upload key', function (): void {
    [$turnKey] = WikiFixtures::secondKey($this->workspace);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
    $fixture = protectedTurnOcrFixture($this, 'turn-ocr-distinct-message', (string) $turnKey->getKey());
    expect($fixture['source']->api_key_id)->toBe($this->key->id)
        ->and($fixture['proof']['api_key_id'])->toBe((string) $turnKey->getKey());

    DB::table('api_keys')->where('id', $this->key->id)->update(['revoked_at' => now()]);

    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $service->markSubmitted(protectedTurnOcrSubmission($this, $fixture['proof'], $attempt['attempt_id']));

    $reservation = BillingReservation::query()->firstOrFail();

    expect($reservation->api_key_id)->toBe((string) $turnKey->getKey())
        ->and(AiInvocation::query()->findOrFail($reservation->invocation_id)->api_key_id)->toBe((string) $turnKey->getKey())
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('api_key_id'))->toBe((string) $turnKey->getKey());

    Http::assertNothingSent();
});

it('grants no submission with zero credit and no reservation or invocation', function (): void {
    $fixture = protectedTurnOcrFixture($this, 'turn-ocr-zero-message');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);

    expect($this->billingException(fn (): mixed => $service->markSubmitted(protectedTurnOcrSubmission($this, $fixture['proof'], $attempt['attempt_id'])))->errorCode)
        ->toBe('billing_wallet_insufficient')
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('submitted_at'))->toBeNull()
        ->and(BillingReservation::query()->count())->toBe(0)
        ->and(AiInvocation::query()->where('attempt_id', $attempt['attempt_id'])->count())->toBe(0);

    Http::assertNothingSent();
});

it('grants no submission with a missing tariff', function (): void {
    config()->set('wiki_conversion.mistral.tariff', null);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
    $fixture = protectedTurnOcrFixture($this, 'turn-ocr-notariff-message');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);

    expect($this->billingException(fn (): mixed => $service->markSubmitted(protectedTurnOcrSubmission($this, $fixture['proof'], $attempt['attempt_id'])))->errorCode)
        ->toBe('billing_quote_unavailable')
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED)
        ->and(BillingReservation::query()->count())->toBe(0)
        ->and(AiInvocation::query()->where('attempt_id', $attempt['attempt_id'])->count())->toBe(0);

    Http::assertNothingSent();
});

it('grants no submission with a zero project cap', function (): void {
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
    $admin = $this->billingAdmin($this->project->company);
    app(BillingLedger::class)->setLimit((string) $this->project->getKey(), null, '0', null, $admin);
    $fixture = protectedTurnOcrFixture($this, 'turn-ocr-cap-message');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);

    expect($this->billingException(fn (): mixed => $service->markSubmitted(protectedTurnOcrSubmission($this, $fixture['proof'], $attempt['attempt_id'])))->errorCode)
        ->toBe('billing_project_limit_reached')
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED)
        ->and(BillingReservation::query()->count())->toBe(0);

    Http::assertNothingSent();
});

it('refuses duplicate, stale, and revoked turn submissions without a second grant', function (): void {
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
    $fixture = protectedTurnOcrFixture($this, 'turn-ocr-dup-message');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $submission = protectedTurnOcrSubmission($this, $fixture['proof'], $attempt['attempt_id']);
    $service->markSubmitted($submission);

    try {
        $service->markSubmitted($submission);
        $this->fail('A second submission grant was issued');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_submission_already_consumed')->and($error->status)->toBe(409);
    }

    expect(BillingReservation::query()->count())->toBe(1)
        ->and(AiInvocation::query()->where('attempt_id', $attempt['attempt_id'])->count())->toBe(1);

    DB::table('execution_turn_journal')->where('turn_id', $fixture['proof']['turn_id'])->update(['status' => 'completed', 'finished_at' => now()]);
    $staleFixture = protectedTurnOcrFixture($this, 'turn-ocr-stale-message');
    $staleAttempt = $service->reserve($staleFixture['proof']);

    try {
        $service->markSubmitted([...protectedTurnOcrSubmission($this, $staleFixture['proof'], $staleAttempt['attempt_id']), 'fence' => $staleFixture['proof']['fence'] + 1]);
        $this->fail('A stale fence submission was granted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }

    DB::table('api_keys')->where('id', $this->key->id)->update(['revoked_at' => now()]);

    try {
        $service->markSubmitted(protectedTurnOcrSubmission($this, $staleFixture['proof'], $staleAttempt['attempt_id']));
        $this->fail('A revoked turn key submission was granted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('forbidden_scope')->and($error->status)->toBe(403);
    }

    expect(BillingReservation::query()->count())->toBe(1)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $staleAttempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED);

    Http::assertNothingSent();
});

it('rejects a direct spreadsheet format without claiming a generated PDF proof', function (): void {
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
    $fixture = protectedTurnOcrFixture($this, 'turn-ocr-xlsx-message', prepareArtifact: false);
    $metadata = $fixture['source']->metadata;
    $metadata['format'] = 'xlsx';
    DB::table('chat_attachments')->where('id', $fixture['source']->id)->update([
        'mime_type' => 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
        'metadata' => json_encode($metadata, JSON_THROW_ON_ERROR),
    ]);
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);

    expect(fn () => $service->markSubmitted(protectedTurnOcrSubmission($this, $fixture['proof'], $attempt['attempt_id'])))
        ->toThrow(WikiException::class, 'protected ocr prepared artifact required')
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED)
        ->and(BillingReservation::query()->count())->toBe(0)
        ->and(AiInvocation::query()->where('attempt_id', $attempt['attempt_id'])->count())->toBe(0);

    Http::assertNothingSent();
});

it('rejects an unrelated protected attempt through the billing primitive', function (): void {
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
    $fixture = protectedTurnOcrFixture($this, 'turn-ocr-unrelated-message');
    $service = app(ProtectedOcrAttemptService::class);
    $service->reserve($fixture['proof']);
    $turnId = $fixture['proof']['turn_id'];
    $unrelatedAttemptId = 'pcr_'.Str::ulid();
    $invocation = $this->billingInvocation($this->project, $this->key, $this->workspace, $turnId, [
        'provider' => 'mistral',
        'purpose' => 'ocr',
        'provider_account' => 'test-account',
        'requested_model' => 'mistral-ocr-4-1',
        'attempt_id' => $unrelatedAttemptId,
        'logical_request_id' => $unrelatedAttemptId,
        'owner_token' => $fixture['proof']['claim_token'],
        'status' => 'prepared',
        'usage' => [],
        'metadata' => ['tariff' => protectedTurnOcrTariff(), 'protected_ocr' => ['attempt_id' => 'pcr_missing', 'input_id' => $fixture['proof']['input_id'], 'attachment_id' => $fixture['proof']['attachment_id'], 'revision' => $fixture['proof']['revision'], 'original_sha256' => $fixture['proof']['original_sha256'], 'original_bytes' => $fixture['proof']['original_bytes'], 'source_format' => 'pdf', 'prepared_kind' => 'direct']],
    ]);
    $this->billingLongLease($invocation);
    $context = new ReservationContext(
        (string) $this->project->company_id,
        (string) $this->project->getKey(),
        (string) $this->key->getKey(),
        (string) $this->workspace->getKey(),
        (string) $this->chat->getKey(),
        $turnId,
        'turn',
        $turnId,
    );
    $source = new ReservationSource('ai_invocation', (string) $invocation->getKey(), $fixture['proof']['claim_token'], $fixture['proof']['claim_token'], $fixture['proof']['fence']);

    expect($this->billingException(fn (): mixed => app(BillingLedger::class)->admitProtectedTurnMistralOcr($context, $source, 'invocation:'.$invocation->getKey()))->errorCode)
        ->toBe('billing_source_unbound')
        ->and(BillingReservation::query()->count())->toBe(0);

    Http::assertNothingSent();
});

it('settles reported pages once at the frozen tariff without a duplicate debit', function (): void {
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
    $fixture = protectedTurnOcrFixture($this, 'turn-ocr-settle-message');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $service->markSubmitted(protectedTurnOcrSubmission($this, $fixture['proof'], $attempt['attempt_id']));
    $invocation = AiInvocation::query()->where('attempt_id', $attempt['attempt_id'])->firstOrFail();
    $frozenTariff = $invocation->metadata['tariff'];

    config()->set('wiki_conversion.mistral.tariff', protectedTurnOcrTariff(['unit_price' => '0.5']));
    $evidence = app(ConversionCostEvidence::class)->evidence('mistral', 'test-account', ['pages_processed' => 2], 'mistral-ocr-4-1', $frozenTariff);
    $first = app(UsageRecorder::class)->observe((string) $invocation->getKey(), 'result:synthetic-turn-ocr', $evidence);
    $second = app(UsageRecorder::class)->observe((string) $invocation->getKey(), 'result:synthetic-turn-ocr', $evidence);

    $reservation = BillingReservation::query()->where('invocation_id', $invocation->getKey())->firstOrFail();

    expect($second->getKey())->toBe($first->getKey())
        ->and($reservation->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and($reservation->settled_amount)->toBe('0.008000000000')
        ->and($reservation->max_amount)->toBe('0.000000000000')
        ->and(BillingWallet::query()->where('company_id', $this->project->company_id)->value('balance_amount'))->toBe('0.992000000000')
        ->and(BillingWallet::query()->where('company_id', $this->project->company_id)->value('reserved_amount'))->toBe('0.000000000000')
        ->and(DB::table('billing_transactions')->where('reservation_id', $reservation->getKey())->where('kind', 'consumption')->count())->toBe(1);

    Http::assertNothingSent();
});

it('denies submission when billing is disabled without invocation or reservation', function (): void {
    config()->set('billing.enabled', false);
    config()->set('wiki_conversion.mistral.tariff', null);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
    $fixture = protectedTurnOcrFixture($this, 'turn-ocr-disabled-message');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);

    expect($this->billingException(fn (): mixed => $service->markSubmitted(protectedTurnOcrSubmission($this, $fixture['proof'], $attempt['attempt_id'])))->errorCode)
        ->toBe('billing_disabled')
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('submitted_at'))->toBeNull()
        ->and(BillingReservation::query()->count())->toBe(0)
        ->and(AiInvocation::query()->where('attempt_id', $attempt['attempt_id'])->count())->toBe(0);

    Http::assertNothingSent();
});

it('admits a native stored original with the accepted ocr text pin', function (): void {
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
    $fixture = protectedTurnOcrFixture($this, 'turn-ocr-native-message');
    DB::table('chat_attachments')->where('id', $fixture['source']->id)->update(['mode' => 'native']);
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $submitted = $service->markSubmitted(protectedTurnOcrSubmission($this, $fixture['proof'], $attempt['attempt_id']));

    expect($submitted['status'])->toBe(ProtectedOcrAttemptService::STATUS_SUBMITTED)
        ->and(BillingReservation::query()->count())->toBe(1)
        ->and(AiInvocation::query()->where('attempt_id', $attempt['attempt_id'])->value('status'))->toBe('submitting');

    Http::assertNothingSent();
});

it('keeps the zero hold constraint narrow to typed turn identity', function (): void {
    expect(DB::getDriverName())->toBe('pgsql');
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
    $fixture = protectedTurnOcrFixture($this, 'turn-ocr-constraint-message');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $service->markSubmitted(protectedTurnOcrSubmission($this, $fixture['proof'], $attempt['attempt_id']));
    $reservation = BillingReservation::query()->firstOrFail();

    expect(fn () => DB::transaction(fn () => DB::table('billing_reservations')->where('id', $reservation->getKey())->update(['turn_id' => null])))
        ->toThrow(QueryException::class);
    expect(fn () => DB::transaction(fn () => DB::table('billing_reservations')->where('id', $reservation->getKey())->update(['origin_type' => 'wiki_operation'])))
        ->toThrow(QueryException::class);
    expect(fn () => DB::transaction(fn () => DB::table('billing_reservations')->where('id', $reservation->getKey())->update(['max_amount' => '0.005000000000'])))
        ->toThrow(QueryException::class);
    expect(fn () => DB::transaction(fn () => DB::table('billing_reservations')->where('id', $reservation->getKey())->update(['origin_id' => 'turn_mismatch'])))
        ->toThrow(QueryException::class);
    expect(fn () => DB::transaction(fn () => DB::table('billing_reservations')->where('id', $reservation->getKey())->update(['source_id' => 'inv_mismatch'])))
        ->toThrow(QueryException::class);

    Http::assertNothingSent();
});

it('keeps the general reservation route closed to protected turn OCR while the dedicated route admits it', function (): void {
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
    $fixture = protectedTurnOcrFixture($this, 'turn-ocr-route-separation-message');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    [$invocation, $context, $source] = protectedTurnOcrDedicatedBinding(
        $this,
        $fixture['proof'],
        $attempt['attempt_id'],
        function (array $overrides) use ($fixture): AiInvocation {
            $invocation = $this->billingInvocation($this->project, $this->key, $this->workspace, $fixture['proof']['turn_id'], $overrides);
            $this->billingLongLease($invocation);

            return $invocation;
        },
    );

    expect($this->billingException(fn (): mixed => app(BillingLedger::class)->reserve($context, $source, '1.00', 'invocation:'.$invocation->getKey()))->errorCode)
        ->toBe('billing_source_mismatch')
        ->and(BillingReservation::query()->count())->toBe(0);

    $admitted = app(BillingLedger::class)->admitProtectedTurnMistralOcr($context, $source, 'invocation:'.$invocation->getKey());

    expect($admitted->id)->not->toBeNull()
        ->and(BillingReservation::query()->count())->toBe(1)
        ->and(BillingReservation::query()->firstOrFail()->admission_mode)->toBe(BillingReservation::ADMISSION_MODE_MISTRAL_OCR_NO_HOLD);

    $native = $this->billingInvocation($this->project, $this->key, $this->workspace, $fixture['proof']['turn_id']);
    $nativeSnapshot = app(BillingLedger::class)->checkAdmission($this->billingContext($this->project->company, $this->project, $this->key, $this->workspace, $fixture['proof']['turn_id']), $this->billingSource($native), '1.00');

    expect($nativeSnapshot->allowed)->toBeTrue();

    Http::assertNothingSent();
});

it('requires persisted opt-in and a running claim in dedicated billing', function (): void {
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
    $fixture = protectedTurnOcrFixture($this, 'turn-ocr-claim-scope-message');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    [$invocation, $context, $source] = protectedTurnOcrDedicatedBinding(
        $this,
        $fixture['proof'],
        $attempt['attempt_id'],
        function (array $overrides) use ($fixture): AiInvocation {
            $invocation = $this->billingInvocation($this->project, $this->key, $this->workspace, $fixture['proof']['turn_id'], $overrides);
            $this->billingLongLease($invocation);

            return $invocation;
        },
    );
    $key = 'invocation:'.$invocation->getKey();

    DB::table('execution_turn_journal')->where('turn_id', $fixture['proof']['turn_id'])->update(['completion_payload' => json_encode(['anonymize' => false], JSON_THROW_ON_ERROR)]);

    expect($this->billingException(fn (): mixed => app(BillingLedger::class)->admitProtectedTurnMistralOcr($context, $source, $key))->errorCode)
        ->toBe('billing_source_unbound')
        ->and(BillingReservation::query()->count())->toBe(0);

    DB::table('execution_turn_journal')->where('turn_id', $fixture['proof']['turn_id'])->update(['completion_payload' => json_encode(['anonymize' => true], JSON_THROW_ON_ERROR), 'status' => 'completed']);

    expect($this->billingException(fn (): mixed => app(BillingLedger::class)->admitProtectedTurnMistralOcr($context, $source, $key))->errorCode)
        ->toBe('billing_source_unbound')
        ->and(BillingReservation::query()->count())->toBe(0);

    DB::table('execution_turn_journal')->where('turn_id', $fixture['proof']['turn_id'])->update(['status' => 'running']);
    $admitted = app(BillingLedger::class)->admitProtectedTurnMistralOcr($context, $source, $key);

    expect($admitted->id)->not->toBeNull()
        ->and(BillingReservation::query()->count())->toBe(1);

    Http::assertNothingSent();
});

it('fails closed when a reservation already exists for a still reserved protected attempt', function (): void {
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
    $fixture = protectedTurnOcrFixture($this, 'turn-ocr-reused-reservation-message');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    [$invocation, $context, $source] = protectedTurnOcrDedicatedBinding(
        $this,
        $fixture['proof'],
        $attempt['attempt_id'],
        function (array $overrides) use ($fixture): AiInvocation {
            $invocation = $this->billingInvocation($this->project, $this->key, $this->workspace, $fixture['proof']['turn_id'], $overrides);
            $this->billingLongLease($invocation);

            return $invocation;
        },
    );
    $key = 'invocation:'.$invocation->getKey();
    app(BillingLedger::class)->admitProtectedTurnMistralOcr($context, $source, $key);

    expect($this->billingException(fn (): mixed => app(BillingLedger::class)->admitProtectedTurnMistralOcr($context, $source, $key))->errorCode)
        ->toBe('billing_reservation_conflict')
        ->and($this->billingException(fn (): mixed => app(BillingLedger::class)->admitProtectedTurnMistralOcr($context, $source, 'invocation:second-'.$invocation->getKey()))->errorCode)
        ->toBe('billing_reservation_conflict')
        ->and(BillingReservation::query()->count())->toBe(1)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED)
        ->and(AiInvocation::query()->findOrFail($invocation->getKey())->status)->toBe('prepared');

    Http::assertNothingSent();
});

it('refuses dedicated admission for a direct DOCX artifact and for a DOCX PDF substitution', function (string $kind, string $key): void {
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
    $fixture = protectedTurnOcrFixture($this, $key);
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $pages = $kind === 'docx_pdf' ? 1 : null;
    DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->update([
        'prepared_kind' => $kind,
        'prepared_source_format' => 'docx',
        'prepared_sha256' => $fixture['proof']['original_sha256'],
        'prepared_bytes' => $fixture['proof']['original_bytes'],
        'prepared_pages' => $pages,
    ]);
    $invocation = $this->billingInvocation($this->project, $this->key, $this->workspace, $fixture['proof']['turn_id'], [
        'provider' => 'mistral',
        'purpose' => 'ocr',
        'provider_account' => 'test-account',
        'requested_model' => 'mistral-ocr-4-1',
        'attempt_id' => $attempt['attempt_id'],
        'logical_request_id' => $attempt['attempt_id'],
        'owner_token' => $fixture['proof']['claim_token'],
        'status' => 'prepared',
        'usage' => [],
        'metadata' => ['tariff' => protectedTurnOcrTariff(), 'protected_ocr' => ['attempt_id' => $attempt['attempt_id'], 'input_id' => $fixture['proof']['input_id'], 'attachment_id' => $fixture['proof']['attachment_id'], 'revision' => $fixture['proof']['revision'], 'original_sha256' => $fixture['proof']['original_sha256'], 'original_bytes' => $fixture['proof']['original_bytes'], 'source_format' => 'docx', 'prepared_kind' => $kind, 'prepared_sha256' => $fixture['proof']['original_sha256'], 'prepared_bytes' => $fixture['proof']['original_bytes'], 'prepared_pages' => $pages]],
    ]);
    $this->billingLongLease($invocation);
    $context = new ReservationContext(
        (string) $this->project->company_id,
        (string) $this->project->getKey(),
        (string) $this->key->getKey(),
        (string) $this->workspace->getKey(),
        (string) $this->chat->getKey(),
        $fixture['proof']['turn_id'],
        'turn',
        $fixture['proof']['turn_id'],
    );
    $source = new ReservationSource('ai_invocation', (string) $invocation->getKey(), $fixture['proof']['claim_token'], $fixture['proof']['claim_token'], $fixture['proof']['fence']);

    expect($this->billingException(fn (): mixed => app(BillingLedger::class)->admitProtectedTurnMistralOcr($context, $source, 'invocation:'.$invocation->getKey()))->errorCode)
        ->toBe('billing_source_mismatch')
        ->and(BillingReservation::query()->count())->toBe(0)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED);

    Http::assertNothingSent();
})->with([
    ['direct', 'turn-ocr-direct-docx-message'],
    ['docx_pdf', 'turn-ocr-docx-pdf-substitution-message'],
]);
