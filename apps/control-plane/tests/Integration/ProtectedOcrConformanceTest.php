<?php

declare(strict_types=1);

use App\Jobs\CleanupProtectedOcr;
use App\Jobs\RunProtectedOcr;
use App\Models\AiInvocation;
use App\Models\AiUsageScope;
use App\Models\BillingReservation;
use App\Models\Chat;
use App\Services\Billing\BillingLedger;
use Illuminate\Contracts\Process\ProcessResult;
use Illuminate\Http\Client\Request;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Process;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Facades\URL;
use Tests\Support\BillingFixtures;
use Tests\Support\WikiFixtures;

require_once __DIR__.'/../Support/ChatAttachmentFixtures.php';
require_once __DIR__.'/../Support/ProtectedOcrFixtures.php';

trait UsesCommittedOcrFixtures
{
    public function refreshDatabase(): void
    {
        expect(getenv('ENVAI_OCR_CONFORMANCE'))->toBe('1')
            ->and(app()->environment())->toBe('testing')
            ->and(config('database.default'))->toBe('pgsql')
            ->and(config('database.connections.pgsql.host'))->toBe('pgsql')
            ->and(config('database.connections.pgsql.url'))->toBeEmpty()
            ->and(DB::scalar('select current_database()'))->toBe('ocr_conformance')
            ->and(DB::transactionLevel())->toBe(0);
        $this->assertDatabaseCount('chat_message_inputs', 0);
    }
}

uses(BillingFixtures::class, UsesCommittedOcrFixtures::class);

function runOcrConformanceAcceptance(array $input): ProcessResult
{
    return Process::timeout(15)->input(json_encode($input, JSON_THROW_ON_ERROR))->run(['/conformance/accept-turn']);
}

it('processes a pinned PDF once only after the Go runtime accepts its Laravel input', function (): void {
    config([
        'billing.enabled' => true,
        'chat_attachments.enabled' => true,
        'chat_attachments.disk' => 'local',
        'chat_attachments.service_token' => 'attachment-service',
        'chat_attachments.protected_ocr_enabled' => true,
        'queue.default' => 'database',
        'wiki_conversion.mistral.api_key' => 'test-api-key',
        'wiki_conversion.mistral.account_id' => 'test-account',
        'wiki_conversion.mistral.tariff' => protectedOcrAttemptTariff(),
    ]);
    URL::forceScheme('https');
    $pdf = protectedPdfContents([['text' => 'Synthetic OCR source']]);
    $receipt = protectedOcrAttemptReceipt();
    $receipt['response']['usage_info']['doc_size_bytes'] = strlen($pdf);
    $send = null;
    Http::fake(['https://api.mistral.ai/v1/ocr' => function () use ($receipt, &$send) {
        $artifact = DB::table('chat_protected_ocr_provider_objects')->sole();
        $send = [
            'key' => $artifact->storage_key,
            'bytes' => Storage::disk($artifact->storage_disk)->get($artifact->storage_key),
            'reservation_status' => BillingReservation::query()->sole()->status,
        ];

        return Http::response($receipt['response'], 200, ['x-request-id' => $receipt['request_id']]);
    }]);

    ['company' => $company, 'project' => $project, 'key' => $key, 'workspace' => $workspace, 'token' => $token] = WikiFixtures::tenant();
    $chat = Chat::factory()->create(['workspace_id' => $workspace->id, 'project_id' => $project->id, 'created_by_user_id' => null]);
    $scope = ['project_id' => $project->id, 'api_key_id' => $key->id, 'workspace_id' => $workspace->id, 'chat_id' => $chat->id];
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));

    $attachment = $this->withToken($token)->withHeaders(['X-Envai-Contract-Version' => '3', 'Idempotency-Key' => 'ocr-conformance-upload'])
        ->post('/api/v1/workspaces/'.$workspace->id.'/chats/'.$chat->id.'/attachments', [
            'file' => UploadedFile::fake()->createWithContent('synthetic.pdf', $pdf),
        ])->assertAccepted()->assertJsonPath('data.lifecycle', 'ready')->json('data.attachment_id');
    $this->assertDatabaseCount('jobs', 0);
    Http::assertNothingSent();

    $resolve = fn (array $body) => $this->flushHeaders()->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', [...$scope, ...$body]);
    $prepare = ['message' => 'Read the synthetic page', 'attachment_ids' => [$attachment], 'idempotency_key' => 'ocr-conformance-turn', 'anonymize' => true];
    $prepared = $resolve($prepare)->assertOk()->assertJsonPath('data.anonymize', true)
        ->assertJsonPath('data.manifest.0.mode', 'ocr_text')->json('data');
    $pin = ['attachment_id' => $attachment, 'revision' => 1, 'sha256' => hash('sha256', $pdf), 'bytes' => strlen($pdf)];
    expect(array_intersect_key($prepared['manifest'][0], $pin))->toEqual($pin);
    $binding = [...$pin, 'input_id' => $prepared['input_id'], 'turn_id' => $prepared['turn_id']];
    $input = DB::table('chat_message_inputs')->where('id', $binding['input_id']);
    $persisted = $input->sole();
    expect($persisted->snapshot_state)->toBe('ready')->and($persisted->accepted_at)->toBeNull();
    $snapshot = json_decode($persisted->private_files, true, 16, JSON_THROW_ON_ERROR)[0];
    expect(Storage::disk('local')->get($snapshot['storage_key']))->toBe($pdf)
        ->and(Storage::disk('local')->getVisibility($snapshot['storage_key']))->toBe('private');
    $poll = fn (string $token, int $fence) => $resolve(['content' => [...$binding, 'purpose' => 'ocr_text', 'claim_token' => $token, 'fence' => $fence]]);
    $poll('claim-not-yet-accepted', 1)->assertNotFound()->assertJsonPath('error.code', 'protected_ocr_attempt_unavailable');
    $acceptanceInput = [...$scope, 'team_id' => $chat->team_id, 'anonymize' => $prepared['anonymize'], 'input_id' => $binding['input_id'], 'turn_id' => $binding['turn_id']];
    expect(DB::transactionLevel())->toBe(0);
    $rejected = runOcrConformanceAcceptance([...$acceptanceInput, 'input_id' => 'cmi_00000000000000000000000000']);
    expect($rejected->exitCode())->toBe(1)
        ->and($rejected->errorOutput())->toContain('completions: turn claim unavailable')
        ->and($input->sole()->accepted_at)->toBeNull()
        ->and(Storage::disk('local')->allFiles('chat-protected-ocr'))->toBe([]);
    foreach (['execution_turn_journal', 'chat_protected_ocr_attempts', 'chat_protected_ocr_provider_objects', 'billing_reservations', 'jobs'] as $table) {
        $this->assertDatabaseCount($table, 0);
    }
    Http::assertNothingSent();

    $claim = json_decode(runOcrConformanceAcceptance($acceptanceInput)->throw()->output(), true, 16, JSON_THROW_ON_ERROR);
    expect($claim['TurnID'])->toBe($binding['turn_id'])->and($claim['Replayed'])->toBeFalse();
    expect($input->sole()->accepted_at)->not->toBeNull()->and($input->sole()->manifest)->toBe($persisted->manifest);
    $this->assertDatabaseHas('execution_turn_journal', [...$scope, 'turn_id' => $binding['turn_id'], 'claim_token' => $claim['Token'], 'fence' => $claim['Fence'], 'status' => 'running']);
    $usageScope = AiUsageScope::query()->sole();
    expect($usageScope->origin_id)->toBe($binding['turn_id'])->and($usageScope->origin_type)->toBe('turn');
    $this->assertDatabaseCount('jobs', 0);
    Http::assertNothingSent();

    for ($i = 0; $i < 2; $i++) {
        $poll($claim['Token'], $claim['Fence'])->assertOk()->assertExactJson(['data' => [...$binding, 'status' => 'pending']]);
    }
    $attempt = DB::table('chat_protected_ocr_attempts')->sole();
    $queued = DB::table('jobs')->sole();
    $payload = json_decode($queued->payload, true, 16, JSON_THROW_ON_ERROR);
    expect($queued->queue)->toBe('protected-ocr')
        ->and($payload['displayName'])->toBe(RunProtectedOcr::class)
        ->and($payload['data']['command'])->toContain($attempt->id)->not->toContain($claim['Token'], $pin['sha256']);
    Http::assertNothingSent();

    $work = fn () => $this->artisan('queue:work', ['connection' => 'protected-ocr', '--once' => true, '--tries' => 1])->assertSuccessful()->run();
    $work();
    $attempt = DB::table('chat_protected_ocr_attempts')->sole();
    $artifact = DB::table('chat_protected_ocr_provider_objects')->sole();
    expect($attempt->status)->toBe('completed')
        ->and($artifact->attempt_id)->toBe($attempt->id)
        ->and($attempt->prepared_storage_key)->toBe($artifact->storage_key)
        ->and($attempt->prepared_sha256)->toBe($pin['sha256'])
        ->and((int) $attempt->prepared_bytes)->toBe($pin['bytes'])
        ->and((int) $attempt->prepared_pages)->toBe(1)
        ->and($send)->toBe(['key' => $artifact->storage_key, 'bytes' => $pdf, 'reservation_status' => BillingReservation::STATUS_HELD])
        ->and(Storage::disk($artifact->storage_disk)->getVisibility($artifact->storage_key))->toBe('private');
    $text = $receipt['response']['pages'][0]['markdown'];
    expect($attempt->receipt_sealed)->not->toBeEmpty()->not->toContain($text);
    $ready = ['data' => [...$binding, 'status' => 'ready', 'text' => $text]];
    $response = $poll($claim['Token'], $claim['Fence'])->assertOk()->assertExactJson($ready);
    expect($response->headers->get('Cache-Control'))->toContain('no-store');

    $replay = json_decode(runOcrConformanceAcceptance($acceptanceInput)->throw()->output(), true, 16, JSON_THROW_ON_ERROR);
    expect($replay['Replayed'])->toBeTrue();
    $resolve($prepare)->assertOk()->assertJsonPath('data.accepted', true)->assertJsonPath('data.input_id', $binding['input_id']);
    Queue::connection('protected-ocr')->push(new RunProtectedOcr($attempt->id));
    $work();
    $poll($claim['Token'], $claim['Fence'])->assertOk()->assertExactJson($ready);

    Http::assertSentCount(1);
    Http::assertSent(fn (Request $request): bool => $request->method() === 'POST'
        && $request->url() === 'https://api.mistral.ai/v1/ocr'
        && $request['include_image_base64'] === false
        && $request['document']['type'] === 'document_url'
        && parse_url($request['document']['document_url'], PHP_URL_SCHEME) === 'https'
        && parse_url($request['document']['document_url'], PHP_URL_PATH) === '/storage/'.$artifact->storage_key);
    $reservation = BillingReservation::query()->sole();
    $invocation = AiInvocation::query()->sole();
    expect($invocation->attempt_id)->toBe($attempt->id)
        ->and($invocation->status)->toBe('completed')
        ->and($reservation->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and($reservation->max_amount)->toBe('0.000000000000')
        ->and($reservation->settled_amount)->toBe('0.004000000000');
    $debit = DB::table('billing_transactions')->where('kind', 'consumption')->sole();
    expect($debit->reservation_id)->toBe($reservation->id)
        ->and($debit->project_id)->toBe($project->id)
        ->and($debit->api_key_id)->toBe($key->id)
        ->and($debit->amount)->toBe('-0.004000000000')
        ->and($debit->currency)->toBe('EUR');
    $this->assertDatabaseCount('chat_message_inputs', 1);
    $this->assertDatabaseCount('execution_turn_journal', 1);
    $this->assertDatabaseCount('chat_protected_ocr_attempts', 1);
    $this->assertDatabaseCount('chat_protected_ocr_provider_objects', 1);
    $this->assertDatabaseCount('failed_jobs', 0);
    expect(Storage::disk('local')->allFiles('chat-protected-ocr'))->toBe([$artifact->storage_key]);
    $cleanup = DB::table('jobs')->sole();
    expect(json_decode($cleanup->payload, true, 16, JSON_THROW_ON_ERROR)['displayName'])->toBe(CleanupProtectedOcr::class);
});
