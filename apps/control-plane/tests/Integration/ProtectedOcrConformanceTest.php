<?php

declare(strict_types=1);

use App\Jobs\CleanupProtectedOcr;
use App\Jobs\RunProtectedOcr;
use App\Models\AiInvocation;
use App\Models\AiUsageScope;
use App\Models\BillingReservation;
use App\Models\Chat;
use App\Services\Billing\BillingLedger;
use App\Services\ChatAttachments\ProtectedPdfInspector;
use App\Services\Wiki\Conversion\TemporaryDocument;
use Illuminate\Contracts\Process\ProcessResult;
use Illuminate\Http\Client\Request;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Process;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Facades\URL;
use Symfony\Component\Process\Process as SymfonyProcess;
use Tests\Support\BillingFixtures;
use Tests\Support\WikiFixtures;

require_once __DIR__.'/../Support/ChatAttachmentFixtures.php';
require_once __DIR__.'/../Support/ProtectedOcrFixtures.php';

trait UsesCommittedOcrFixtures
{
    public function refreshDatabase(): void
    {
        $database = DB::connection()->getDatabaseName();
        expect(getenv('ENVAI_OCR_CONFORMANCE'))->toBe('1')
            ->and(app()->environment())->toBe('testing')
            ->and(config('database.default'))->toBe('pgsql')
            ->and(config('database.connections.pgsql.host'))->toBe('pgsql')
            ->and(config('database.connections.pgsql.url'))->toBeEmpty()
            ->and($database)->toMatch('/^ocr_conformance_(pdf|docx|direct|mixed)$/')
            ->and(DB::scalar('select current_database()'))->toBe($database)
            ->and(DB::transactionLevel())->toBe(0);
        $this->assertDatabaseCount('chat_message_inputs', 0);
    }
}

trait RunsOcrConformanceCase
{
    private function runOcrConformanceCase(string $format): void
    {
        $isDocx = $format === 'docx';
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
            'chat_attachments.docx_pdf_url' => $isDocx ? 'http://docx-renderer:3000' : '',
            'chat_attachments.docx_pdf_timeout_seconds' => 60,
        ]);
        URL::forceScheme('https');
        $source = $isDocx ? ocrConformanceDocxBytes() : protectedPdfContents([['text' => 'Synthetic OCR source']]);
        $filename = $isDocx ? 'synthetic.docx' : 'synthetic.pdf';
        $expectedKind = $isDocx ? 'docx_pdf' : 'direct';
        $expectedMarker = $isDocx ? 'Synthetic OCR fixture for BudgetMind.' : 'Synthetic OCR source';
        $receipt = $isDocx ? null : protectedOcrAttemptReceipt();
        if ($receipt !== null) {
            $receipt['response']['usage_info']['doc_size_bytes'] = strlen($source);
        }
        $send = null;
        Http::fake(['https://api.mistral.ai/v1/ocr' => function () use (&$send, $isDocx, $receipt) {
            $artifact = DB::table('chat_protected_ocr_provider_objects')->sole();
            $attempt = DB::table('chat_protected_ocr_attempts')->where('id', $artifact->attempt_id)->firstOrFail();
            $bytes = Storage::disk($artifact->storage_disk)->get($artifact->storage_key);
            $send = [
                'key' => $artifact->storage_key,
                'bytes' => $bytes,
                'sha256' => hash('sha256', $bytes),
                'prepared_sha256' => $attempt->prepared_sha256,
                'prepared_kind' => $attempt->prepared_kind,
                'prepared_source_format' => $attempt->prepared_source_format,
                'prepared_pages' => (int) $attempt->prepared_pages,
                'reservation_status' => BillingReservation::query()->sole()->status,
            ];
            if (! $isDocx) {
                return Http::response($receipt['response'], 200, ['x-request-id' => $receipt['request_id']]);
            }
            $count = max(1, (int) $attempt->prepared_pages);
            $response = [
                'model' => 'mistral-ocr-4-1',
                'pages' => array_map(fn (int $index): array => ['index' => $index, 'markdown' => 'Synthetic result page '.$index, 'images' => []], range(0, $count - 1)),
                'usage_info' => ['pages_processed' => $count, 'doc_size_bytes' => strlen($bytes)],
            ];

            return Http::response($response, 200, ['x-request-id' => 'synthetic-docx-ocr-request']);
        }]);

        ['company' => $company, 'project' => $project, 'key' => $key, 'workspace' => $workspace, 'token' => $token] = WikiFixtures::tenant();
        $chat = Chat::factory()->create(['workspace_id' => $workspace->id, 'project_id' => $project->id, 'created_by_user_id' => null]);
        $scope = ['project_id' => $project->id, 'api_key_id' => $key->id, 'workspace_id' => $workspace->id, 'chat_id' => $chat->id];
        app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));

        $attachment = $this->withToken($token)->withHeaders(['X-Envai-Contract-Version' => '3', 'Idempotency-Key' => 'ocr-conformance-'.$format.'-upload'])
            ->post('/api/v1/workspaces/'.$workspace->id.'/chats/'.$chat->id.'/attachments', [
                'file' => UploadedFile::fake()->createWithContent($filename, $source),
            ])->assertAccepted()->assertJsonPath('data.lifecycle', 'ready')->json('data.attachment_id');
        $this->assertDatabaseCount('jobs', 0);
        Http::assertNothingSent();

        $resolve = fn (array $body) => $this->flushHeaders()->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', [...$scope, ...$body]);
        $prepare = ['message' => 'Read the synthetic page', 'attachment_ids' => [$attachment], 'idempotency_key' => 'ocr-conformance-'.$format.'-turn', 'anonymize' => true];
        $prepared = $resolve($prepare)->assertOk()->assertJsonPath('data.anonymize', true)
            ->assertJsonPath('data.manifest.0.mode', 'ocr_text')->json('data');
        $pin = ['attachment_id' => $attachment, 'revision' => 1, 'sha256' => hash('sha256', $source), 'bytes' => strlen($source)];
        expect(array_intersect_key($prepared['manifest'][0], $pin))->toEqual($pin);
        $binding = [...$pin, 'input_id' => $prepared['input_id'], 'turn_id' => $prepared['turn_id']];
        $input = DB::table('chat_message_inputs')->where('id', $binding['input_id']);
        $persisted = $input->sole();
        expect($persisted->snapshot_state)->toBe('ready')->and($persisted->accepted_at)->toBeNull();
        $snapshot = json_decode($persisted->private_files, true, 16, JSON_THROW_ON_ERROR)[0];
        expect(Storage::disk('local')->get($snapshot['storage_key']))->toBe($source)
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
        $pages = (int) $attempt->prepared_pages;
        $verifiedPath = TemporaryDocument::create();
        try {
            file_put_contents($verifiedPath, $send['bytes']);
            $verifiedPages = app(ProtectedPdfInspector::class)->inspect($verifiedPath)['pages'];
            $textProcess = new SymfonyProcess([(string) config('wiki_conversion.pdftotext', 'pdftotext'), '--', $verifiedPath, '-']);
            $textProcess->mustRun();
            $extractedText = $textProcess->getOutput();
        } finally {
            unlink($verifiedPath);
        }
        expect($attempt->status)->toBe('completed')
            ->and($artifact->attempt_id)->toBe($attempt->id)
            ->and($attempt->prepared_storage_key)->toBe($artifact->storage_key)
            ->and($attempt->prepared_kind)->toBe($expectedKind)
            ->and($attempt->prepared_source_format)->toBe($format)
            ->and($attempt->prepared_sha256)->toBe($send['prepared_sha256'])
            ->and((int) $attempt->prepared_bytes)->toBe(strlen($send['bytes']))
            ->and($pages)->toBeGreaterThanOrEqual(1)
            ->and($verifiedPages)->toBe($pages)
            ->and($extractedText)->toContain($expectedMarker)
            ->and(str_starts_with($send['bytes'], '%PDF-'))->toBeTrue()
            ->and($send['prepared_kind'])->toBe($expectedKind)
            ->and($send['prepared_source_format'])->toBe($format)
            ->and($send['prepared_pages'])->toBe($pages)
            ->and($send['reservation_status'])->toBe(BillingReservation::STATUS_HELD)
            ->and(Storage::disk($artifact->storage_disk)->get($artifact->storage_key))->toBe($send['bytes'])
            ->and(Storage::disk($artifact->storage_disk)->getVisibility($artifact->storage_key))->toBe('private')
            ->and(Storage::disk('local')->get($snapshot['storage_key']))->toBe($source);
        if ($isDocx) {
            expect($attempt->prepared_sha256)->not->toBe($pin['sha256'])
                ->and($send['bytes'])->not->toBe($source);
        } else {
            expect($attempt->prepared_sha256)->toBe($pin['sha256'])
                ->and((int) $attempt->prepared_bytes)->toBe($pin['bytes'])
                ->and($pages)->toBe(1)
                ->and($send['bytes'])->toBe($source);
        }
        $expectedText = $isDocx
            ? implode("\n\n", array_map(fn (int $index): string => 'Synthetic result page '.$index, range(0, $pages - 1)))
            : $receipt['response']['pages'][0]['markdown'];
        expect($attempt->receipt_sealed)->not->toBeEmpty()->not->toContain($expectedText);
        $ready = ['data' => [...$binding, 'status' => 'ready', 'text' => $expectedText]];
        $response = $poll($claim['Token'], $claim['Fence'])->assertOk()->assertExactJson($ready);
        expect($response->headers->get('Cache-Control'))->toContain('no-store');

        $replay = json_decode(runOcrConformanceAcceptance($acceptanceInput)->throw()->output(), true, 16, JSON_THROW_ON_ERROR);
        expect($replay['Replayed'])->toBeTrue();
        $resolve($prepare)->assertOk()->assertJsonPath('data.accepted', true)->assertJsonPath('data.input_id', $binding['input_id']);
        Queue::connection('protected-ocr')->push(new RunProtectedOcr($attempt->id));
        $work();
        $poll($claim['Token'], $claim['Fence'])->assertOk()->assertExactJson($ready);
        expect(Storage::disk('local')->get($snapshot['storage_key']))->toBe($source);

        Http::assertSentCount(1);
        Http::assertSent(fn (Request $request): bool => $request->method() === 'POST'
            && $request->url() === 'https://api.mistral.ai/v1/ocr'
            && $request['include_image_base64'] === false
            && $request['document']['type'] === 'document_url'
            && parse_url($request['document']['document_url'], PHP_URL_SCHEME) === 'https'
            && parse_url($request['document']['document_url'], PHP_URL_PATH) === '/storage/'.$artifact->storage_key);
        $reservation = BillingReservation::query()->sole();
        $invocation = AiInvocation::query()->sole();
        $expectedSettled = bcmul('0.004', (string) $pages, 12);
        expect($invocation->attempt_id)->toBe($attempt->id)
            ->and($invocation->status)->toBe('completed')
            ->and($invocation->metadata['protected_ocr']['prepared_kind'])->toBe($expectedKind)
            ->and($invocation->metadata['protected_ocr']['source_format'])->toBe($format)
            ->and($invocation->metadata['protected_ocr']['prepared_sha256'])->toBe($attempt->prepared_sha256)
            ->and($invocation->metadata['protected_ocr']['prepared_pages'])->toBe($pages)
            ->and($reservation->status)->toBe(BillingReservation::STATUS_SETTLED)
            ->and($reservation->max_amount)->toBe('0.000000000000')
            ->and($reservation->settled_amount)->toBe($expectedSettled);
        $debit = DB::table('billing_transactions')->where('kind', 'consumption')->sole();
        expect($debit->reservation_id)->toBe($reservation->id)
            ->and($debit->project_id)->toBe($project->id)
            ->and($debit->api_key_id)->toBe($key->id)
            ->and($debit->amount)->toBe('-'.$expectedSettled)
            ->and($debit->currency)->toBe('EUR');
        $this->assertDatabaseCount('chat_message_inputs', 1);
        $this->assertDatabaseCount('execution_turn_journal', 1);
        $this->assertDatabaseCount('chat_protected_ocr_attempts', 1);
        $this->assertDatabaseCount('chat_protected_ocr_provider_objects', 1);
        $this->assertDatabaseCount('failed_jobs', 0);
        expect(Storage::disk('local')->allFiles('chat-protected-ocr'))->toBe([$artifact->storage_key]);
        $cleanup = DB::table('jobs')->sole();
        expect(json_decode($cleanup->payload, true, 16, JSON_THROW_ON_ERROR)['displayName'])->toBe(CleanupProtectedOcr::class);
    }
}

uses(BillingFixtures::class, UsesCommittedOcrFixtures::class, RunsOcrConformanceCase::class);

function runOcrConformanceAcceptance(array $input): ProcessResult
{
    $input['database'] ??= DB::connection()->getDatabaseName();

    return Process::timeout(60)->input(json_encode($input, JSON_THROW_ON_ERROR))->run(['/conformance/accept-turn']);
}

function ocrConformanceDocxBytes(): string
{
    $path = tempnam(sys_get_temp_dir(), 'ocr-conformance-docx-');
    if ($path === false) {
        throw new RuntimeException('Unable to create DOCX fixture');
    }
    $archive = new ZipArchive;
    if ($archive->open($path, ZipArchive::OVERWRITE) !== true) {
        unlink($path);
        throw new RuntimeException('Unable to create DOCX fixture');
    }
    $archive->addFromString('[Content_Types].xml', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>');
    $archive->addFromString('_rels/.rels', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>');
    $archive->addFromString('word/document.xml', '<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t xml:space="preserve">Synthetic OCR fixture for BudgetMind.</w:t></w:r></w:p><w:p><w:r><w:t xml:space="preserve">Contact marta@example.com for details.</w:t></w:r></w:p></w:body></w:document>');
    $archive->close();
    try {
        $contents = file_get_contents($path);
    } finally {
        unlink($path);
    }
    if ($contents === false) {
        throw new RuntimeException('Unable to read DOCX fixture');
    }

    return $contents;
}

it('processes a pinned PDF once only after the Go runtime accepts its Laravel input', function (): void {
    $this->runOcrConformanceCase('pdf');
})->group('ocr-pdf');

it('converts a DOCX to a pinned rendered PDF once only after the Go runtime accepts its Laravel input', function (): void {
    $this->runOcrConformanceCase('docx');
})->group('ocr-docx');

function directTextConformanceSetup($test, array $flags): array
{
    config([
        'billing.enabled' => true,
        'chat_attachments.enabled' => true,
        'chat_attachments.disk' => 'local',
        'chat_attachments.service_token' => 'attachment-service',
        'queue.default' => 'database',
        ...$flags,
    ]);
    URL::forceScheme('https');
    ['company' => $company, 'project' => $project, 'key' => $key, 'workspace' => $workspace, 'token' => $token] = WikiFixtures::tenant();
    $chat = Chat::factory()->create(['workspace_id' => $workspace->id, 'project_id' => $project->id, 'created_by_user_id' => null]);
    $scope = ['project_id' => $project->id, 'api_key_id' => $key->id, 'workspace_id' => $workspace->id, 'chat_id' => $chat->id];
    $upload = fn (string $name, string $content, string $uploadKey) => $test->flushHeaders()->withToken($token)->withHeaders(['X-Envai-Contract-Version' => '3', 'Idempotency-Key' => $uploadKey])
        ->post('/api/v1/workspaces/'.$workspace->id.'/chats/'.$chat->id.'/attachments', ['file' => UploadedFile::fake()->createWithContent($name, $content)])
        ->assertAccepted()->assertJsonPath('data.lifecycle', 'ready')->json('data.attachment_id');
    $resolve = fn (array $body) => $test->flushHeaders()->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', [...$scope, ...$body]);

    return [$company, $project, $key, $workspace, $token, $chat, $scope, $upload, $resolve];
}

it('processes a pinned TXT directly with zero OCR work', function (): void {
    $directText = "Synthetic direct text for the protected turn\n";
    [$company, $project, $key, $workspace, $token, $chat, $scope, $upload, $resolve] = directTextConformanceSetup($this, [
        'chat_attachments.protected_ocr_enabled' => false,
        'chat_attachments.direct_text_enabled' => true,
    ]);
    $txtId = $upload('synthetic.txt', $directText, 'direct-conformance-upload');
    $prepare = ['message' => 'Read the synthetic text', 'attachment_ids' => [$txtId], 'idempotency_key' => 'direct-conformance-turn', 'anonymize' => true, 'direct_text_supported' => true];
    $prepared = $resolve($prepare)->assertOk()->assertJsonPath('data.anonymize', true)
        ->assertJsonPath('data.manifest.0.mode', 'direct_text')->json('data');
    $pin = ['attachment_id' => $txtId, 'revision' => 1, 'sha256' => hash('sha256', $directText), 'bytes' => strlen($directText)];
    expect(array_intersect_key($prepared['manifest'][0], $pin))->toEqual($pin);
    $binding = [...$pin, 'input_id' => $prepared['input_id'], 'turn_id' => $prepared['turn_id']];
    $direct = fn (string $claimToken, int $fence) => $resolve(['content' => [...$binding, 'purpose' => 'direct_text', 'claim_token' => $claimToken, 'fence' => $fence]]);
    $direct('claim-not-yet-accepted', 1)->assertNotFound()->assertJsonPath('error.code', 'attachment_input_unavailable');
    $acceptanceInput = [...$scope, 'team_id' => $chat->team_id, 'anonymize' => $prepared['anonymize'], 'input_id' => $binding['input_id'], 'turn_id' => $binding['turn_id']];
    expect(DB::transactionLevel())->toBe(0);
    $claim = json_decode(runOcrConformanceAcceptance($acceptanceInput)->throw()->output(), true, 16, JSON_THROW_ON_ERROR);
    expect($claim['TurnID'])->toBe($binding['turn_id'])->and($claim['Replayed'])->toBeFalse();
    $direct($claim['Token'], $claim['Fence'] + 1)->assertNotFound();
    $resolved = $direct($claim['Token'], $claim['Fence'])->assertOk()->json('data');
    expect($resolved['input_id'])->toBe($binding['input_id'])
        ->and($resolved['attachment_id'])->toBe($txtId)
        ->and($resolved['mode'])->toBe('direct_text')
        ->and((int) $resolved['revision'])->toBe(1)
        ->and($resolved['sha256'])->toBe($pin['sha256'])
        ->and((int) $resolved['bytes'])->toBe($pin['bytes'])
        ->and(base64_decode((string) $resolved['data_base64'], true))->toBe($directText);
    $direct($claim['Token'], $claim['Fence'])->assertOk()->assertJsonPath('data.mode', 'direct_text')
        ->assertJsonPath('data.attachment_id', $txtId);
    $resolve($prepare)->assertOk()->assertJsonPath('data.accepted', true)->assertJsonPath('data.input_id', $binding['input_id'])
        ->assertJsonPath('data.manifest.0.mode', 'direct_text');
    $this->assertDatabaseCount('chat_protected_ocr_attempts', 0);
    $this->assertDatabaseCount('chat_protected_ocr_provider_objects', 0);
    $this->assertDatabaseCount('billing_reservations', 0);
    $this->assertDatabaseCount('billing_transactions', 0);
    $this->assertDatabaseCount('jobs', 0);
    Http::assertNothingSent();
    expect(Storage::disk('local')->allFiles('chat-protected-ocr'))->toBe([]);
})->group('ocr-direct');

it('processes a mixed TXT and PDF turn with OCR only for the PDF', function (): void {
    $directText = "Synthetic direct text for the protected turn\n";
    $pdf = protectedPdfContents([['text' => 'Synthetic OCR source']]);
    $receipt = protectedOcrAttemptReceipt();
    $receipt['response']['usage_info']['doc_size_bytes'] = strlen($pdf);
    [$company, $project, $key, $workspace, $token, $chat, $scope, $upload, $resolve] = directTextConformanceSetup($this, [
        'chat_attachments.protected_ocr_enabled' => true,
        'chat_attachments.direct_text_enabled' => true,
        'wiki_conversion.mistral.api_key' => 'test-api-key',
        'wiki_conversion.mistral.account_id' => 'test-account',
        'wiki_conversion.mistral.tariff' => protectedOcrAttemptTariff(),
    ]);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));
    Http::fake(['https://api.mistral.ai/v1/ocr' => fn () => Http::response($receipt['response'], 200, ['x-request-id' => $receipt['request_id']])]);
    $mixedTxtId = $upload('mixed.txt', $directText, 'mixed-conformance-txt-upload');
    $mixedPdfId = $upload('mixed.pdf', $pdf, 'mixed-conformance-pdf-upload');
    $mixedPrepare = ['message' => 'Read both synthetic files', 'attachment_ids' => [$mixedTxtId, $mixedPdfId], 'idempotency_key' => 'mixed-conformance-turn', 'anonymize' => true, 'direct_text_supported' => true];
    $mixedPrepared = $resolve($mixedPrepare)->assertOk()
        ->assertJsonPath('data.manifest.0.mode', 'direct_text')
        ->assertJsonPath('data.manifest.1.mode', 'ocr_text')->json('data');
    $txtPin = ['attachment_id' => $mixedTxtId, 'revision' => 1, 'sha256' => hash('sha256', $directText), 'bytes' => strlen($directText)];
    $pdfPin = ['attachment_id' => $mixedPdfId, 'revision' => 1, 'sha256' => hash('sha256', $pdf), 'bytes' => strlen($pdf)];
    $mixedBinding = [...$txtPin, 'input_id' => $mixedPrepared['input_id'], 'turn_id' => $mixedPrepared['turn_id']];
    $mixedDirect = fn (string $claimToken, int $fence) => $resolve(['content' => [...$mixedBinding, 'purpose' => 'direct_text', 'claim_token' => $claimToken, 'fence' => $fence]]);
    $mixedPoll = fn (string $claimToken, int $fence) => $resolve(['content' => [...$pdfPin, 'input_id' => $mixedPrepared['input_id'], 'turn_id' => $mixedPrepared['turn_id'], 'purpose' => 'ocr_text', 'claim_token' => $claimToken, 'fence' => $fence]]);
    $mixedAcceptance = [...$scope, 'team_id' => $chat->team_id, 'anonymize' => true, 'input_id' => $mixedPrepared['input_id'], 'turn_id' => $mixedPrepared['turn_id']];
    $mixedClaim = json_decode(runOcrConformanceAcceptance($mixedAcceptance)->throw()->output(), true, 16, JSON_THROW_ON_ERROR);
    $mixedResolved = $mixedDirect($mixedClaim['Token'], $mixedClaim['Fence'])->assertOk()->json('data');
    expect($mixedResolved['mode'])->toBe('direct_text')
        ->and(base64_decode((string) $mixedResolved['data_base64'], true))->toBe($directText);
    $mixedPoll($mixedClaim['Token'], $mixedClaim['Fence'])->assertOk()->assertJsonPath('data.status', 'pending');
    $mixedPoll($mixedClaim['Token'], $mixedClaim['Fence'])->assertOk()->assertJsonPath('data.status', 'pending');
    $mixedAttempt = DB::table('chat_protected_ocr_attempts')->sole();
    expect($mixedAttempt->attachment_id)->toBe($mixedPdfId);
    $this->assertDatabaseCount('jobs', 1);
    $snapshot = json_decode(DB::table('chat_message_inputs')->where('id', $mixedPrepared['input_id'])->sole()->private_files, true, 16, JSON_THROW_ON_ERROR);
    $txtSnapshot = collect($snapshot)->firstWhere('attachment_id', $mixedTxtId);
    Storage::disk('local')->put($txtSnapshot['storage_key'], 'tampered direct bytes');
    $tampered = $mixedDirect($mixedClaim['Token'], $mixedClaim['Fence']);
    expect($tampered->status())->toBeIn([409, 503])
        ->and($tampered->json('error.code'))->toContain('checksum');
    $this->assertDatabaseCount('chat_protected_ocr_attempts', 1);
    $this->assertDatabaseCount('jobs', 1);
    Http::assertNothingSent();
    $this->artisan('queue:work', ['connection' => 'protected-ocr', '--once' => true, '--tries' => 1])->assertSuccessful()->run();
    $mixedPoll($mixedClaim['Token'], $mixedClaim['Fence'])->assertOk()
        ->assertJsonPath('data.status', 'ready')
        ->assertJsonPath('data.attachment_id', $mixedPdfId)
        ->assertJsonPath('data.text', $receipt['response']['pages'][0]['markdown']);
    Http::assertSentCount(1);
    $this->assertDatabaseCount('chat_protected_ocr_attempts', 1);
    $this->assertDatabaseCount('chat_protected_ocr_provider_objects', 1);
    expect(DB::table('billing_reservations')->sole()->status)->toBe(BillingReservation::STATUS_SETTLED);
    expect(DB::table('billing_transactions')->where('kind', 'consumption')->count())->toBe(1);
    expect((string) DB::table('billing_transactions')->where('kind', 'consumption')->sole()->amount)->toBe('-0.004000000000');
})->group('ocr-mixed');
