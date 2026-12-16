<?php

declare(strict_types=1);

use App\Jobs\CleanupProtectedOcr;
use App\Jobs\RunProtectedOcr;
use App\Models\AiInvocation;
use App\Models\BillingReservation;
use App\Models\ContentCleanupIntent;
use App\Models\User;
use App\Services\Billing\BillingLedger;
use App\Services\ChatAttachments\MessagePreparation;
use App\Services\ChatAttachments\ProtectedOcrAttemptService;
use App\Services\ChatAttachments\ProtectedOcrBillingAdmission;
use App\Services\ChatAttachments\ProtectedOcrInputPreparer;
use App\Services\ChatAttachments\ProtectedOcrProviderInput;
use App\Services\ChatAttachments\ProtectedOcrWork;
use App\Services\Cleanup\ContentCleanupService;
use App\Services\Cleanup\ContentCutService;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\WikiException;
use Aws\Result;
use GuzzleHttp\Psr7\Utils;
use Illuminate\Database\QueryException;
use Illuminate\Filesystem\AwsS3V3Adapter;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Facades\Storage;
use Symfony\Component\Process\Process;
use Tests\Support\BillingFixtures;
use Tests\Support\FakeFilesystemHttpFake;

require_once __DIR__.'/../../../Support/ChatAttachmentFixtures.php';
require_once __DIR__.'/../../../Support/ProtectedOcrFixtures.php';

uses(BillingFixtures::class);

function protectedOcrAttemptEnableBilling(): void
{
    config()->set('billing.enabled', true);
    config()->set('wiki_conversion.mistral.api_key', 'test-api-key');
    config()->set('wiki_conversion.mistral.account_id', 'test-account');
    config()->set('wiki_conversion.mistral.tariff', protectedOcrAttemptTariff());
    config()->set('chat_attachments.protected_text_enabled', true);
    Http::preventStrayRequests();
}

beforeEach(function (): void {
    $queue = Queue::getFacadeRoot();
    setupChatAttachments($this);
    Queue::swap($queue);
    protectedOcrAttemptEnableBilling();
    config([
        'chat_attachments.docx_pdf_url' => protectedOcrDocxStubUrl('success'),
        'chat_attachments.docx_pdf_timeout_seconds' => 10,
    ]);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
});

function protectedOcrDocxStubUrl(string $mode): string
{
    static $baseUrl = null;
    if ($baseUrl !== null) {
        return $baseUrl.'/'.$mode;
    }
    $socket = stream_socket_server('tcp://127.0.0.1:0');
    if ($socket === false) {
        throw new RuntimeException('Unable to allocate a DOCX renderer stub port');
    }
    $name = stream_socket_get_name($socket, false);
    fclose($socket);
    $port = (int) substr((string) $name, strrpos((string) $name, ':') + 1);
    $router = sys_get_temp_dir().'/protected-ocr-docx-stub-router.php';
    file_put_contents($router, <<<'PHP'
<?php
function protectedOcrStubPdf(string $stream): string
{
    $objects = [
        '1 0 obj<< /Type /Catalog /Pages 2 0 R >>endobj',
        '2 0 obj<< /Type /Pages /Kids [3 0 R] /Count 1 >>endobj',
        '3 0 obj<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>endobj',
        '4 0 obj<< /Length '.strlen($stream)." >>stream\n".$stream."\nendstream\nendobj",
        '5 0 obj<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>endobj',
    ];
    $pdf = "%PDF-1.4\n";
    $offsets = [];
    foreach ($objects as $object) {
        $offsets[] = strlen($pdf);
        $pdf .= $object."\n";
    }
    $xref = strlen($pdf);
    $pdf .= "xref\n0 6\n0000000000 65535 f \n";
    foreach ($offsets as $offset) {
        $pdf .= sprintf("%010d 00000 n \n", $offset);
    }
    $pdf .= "trailer<< /Size 6 /Root 1 0 R >>\nstartxref\n".$xref."\n%%EOF\n";

    return $pdf;
}
function protectedOcrStubPdfFromObjects(array $objects, string $trailerExtra = ''): string
{
    $pdf = "%PDF-1.4\n";
    $offsets = [];
    foreach ($objects as $object) {
        $offsets[] = strlen($pdf);
        $pdf .= $object."\n";
    }
    $xref = strlen($pdf);
    $count = count($objects) + 1;
    $pdf .= "xref\n0 {$count}\n0000000000 65535 f \n";
    foreach ($offsets as $offset) {
        $pdf .= sprintf("%010d 00000 n \n", $offset);
    }
    $pdf .= "trailer<< /Size {$count} /Root 1 0 R {$trailerExtra} >>\nstartxref\n".$xref."\n%%EOF\n";

    return $pdf;
}
function protectedOcrStubImagePdf(): string
{
    $content = 'q 100 0 0 100 100 100 cm /Im1 Do Q';
    $image = "\xFF\x00\x00";

    return protectedOcrStubPdfFromObjects([
        '1 0 obj<< /Type /Catalog /Pages 2 0 R >>endobj',
        '2 0 obj<< /Type /Pages /Kids [3 0 R] /Count 1 >>endobj',
        '3 0 obj<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /XObject << /Im1 6 0 R >> >> >>endobj',
        '4 0 obj<< /Length '.strlen($content)." >>stream\n".$content."\nendstream\nendobj",
        '5 0 obj<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>endobj',
        '6 0 obj<< /Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Length '.strlen($image)." >>stream\n".$image."\nendstream\nendobj",
    ]);
}
function protectedOcrStubEncryptedPdf(): string
{
    $content = 'BT /F1 12 Tf 72 720 Td (Synthetic rendered DOCX text.) Tj ET';

    return protectedOcrStubPdfFromObjects([
        '1 0 obj<< /Type /Catalog /Pages 2 0 R >>endobj',
        '2 0 obj<< /Type /Pages /Kids [3 0 R] /Count 1 >>endobj',
        '3 0 obj<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>endobj',
        '4 0 obj<< /Length '.strlen($content)." >>stream\n".$content."\nendstream\nendobj",
        '5 0 obj<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>endobj',
        '6 0 obj<< /Filter /Standard /V 1 /R 2 /O (owner) /U (user) /P -44 >>endobj',
    ], '/Encrypt 6 0 R');
}
function protectedOcrStubTwoPagePdf(): string
{
    $firstPage = 'BT /F1 12 Tf 72 720 Td (First rendered DOCX page.) Tj ET';
    $secondPage = 'BT /F1 12 Tf 72 720 Td (Second rendered DOCX page.) Tj ET';

    return protectedOcrStubPdfFromObjects([
        '1 0 obj<< /Type /Catalog /Pages 2 0 R >>endobj',
        '2 0 obj<< /Type /Pages /Kids [3 0 R 6 0 R] /Count 2 >>endobj',
        '3 0 obj<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>endobj',
        '4 0 obj<< /Length '.strlen($firstPage)." >>stream\n".$firstPage."\nendstream\nendobj",
        '5 0 obj<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>endobj',
        '6 0 obj<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 7 0 R /Resources << /Font << /F1 5 0 R >> >> >>endobj',
        '7 0 obj<< /Length '.strlen($secondPage)." >>stream\n".$secondPage."\nendstream\nendobj",
    ]);
}
$mode = explode('/', trim((string) parse_url($_SERVER['REQUEST_URI'] ?? '', PHP_URL_PATH), '/'))[0] ?? '';
if ($mode === 'success') {
    header('Content-Type: application/pdf');
    echo protectedOcrStubPdf('BT /F1 12 Tf 72 720 Td (Synthetic rendered DOCX text.) Tj ET');
} elseif ($mode === 'two-pages') {
    header('Content-Type: application/pdf');
    echo protectedOcrStubTwoPagePdf();
} elseif ($mode === 'image') {
    header('Content-Type: application/pdf');
    echo protectedOcrStubImagePdf();
} elseif ($mode === 'malformed') {
    header('Content-Type: application/pdf');
    echo "%PDF-1.4\ngarbage\n%%EOF\n";
} elseif ($mode === 'encrypted') {
    header('Content-Type: application/pdf');
    echo protectedOcrStubEncryptedPdf();
} elseif ($mode === 'truncated') {
    header('Content-Type: application/pdf');
    echo str_replace('%%EOF', '', protectedOcrStubPdf('BT /F1 12 Tf 72 720 Td (Synthetic rendered DOCX text.) Tj ET'));
} elseif ($mode === 'blank') {
    header('Content-Type: application/pdf');
    echo protectedOcrStubPdf('');
} elseif ($mode === 'error') {
    http_response_code(500);
    echo 'conversion failed';
} else {
    http_response_code(404);
}
PHP
    );
    $process = new Process([PHP_BINARY, '-d', 'output_buffering=0', '-S', '127.0.0.1:'.$port, $router]);
    $process->start();
    $GLOBALS['protectedOcrDocxStubProcess'] = $process;
    register_shutdown_function(static function () use ($process): void {
        if ($process->isRunning()) {
            $process->stop(0);
        }
    });
    for ($attempt = 0; $attempt < 100; $attempt++) {
        $connection = @fsockopen('127.0.0.1', $port, $errno, $errstr, 0.2);
        if ($connection !== false) {
            fclose($connection);
            break;
        }
        usleep(50000);
    }
    $baseUrl = 'http://127.0.0.1:'.$port;

    return $baseUrl.'/'.$mode;
}

function protectedOcrAttemptPrepare($test, string $key = 'ocr-attempt-message', array $ids = [], string $message = 'Summarize the protected file'): array
{
    return app(MessagePreparation::class)->prepare([
        'project_id' => $test->project->id,
        'api_key_id' => $test->key->id,
        'workspace_id' => $test->workspace->id,
        'chat_id' => $test->chat->id,
        'message' => $message,
        'attachment_ids' => $ids,
        'idempotency_key' => $key,
        'anonymize' => true,
    ]);
}

function protectedOcrAttemptBind($test, array $prepared): array
{
    $binding = cronRunningTurn($test->workspace, $test->chat, $test->key->id, $prepared['turn_id']);
    DB::table('execution_turn_journal')->where('turn_id', $prepared['turn_id'])->update(['completion_payload' => json_encode(['anonymize' => true], JSON_THROW_ON_ERROR), 'lease_expires_at' => now()->addMinutes(2)]);

    return ['turn_id' => $prepared['turn_id'], ...$binding];
}

function protectedOcrAttemptPromoteToOcrText(string $inputId): void
{
    $row = DB::table('chat_message_inputs')->where('id', $inputId)->firstOrFail();
    $manifest = json_decode((string) $row->manifest, true, 64, JSON_THROW_ON_ERROR);
    foreach ($manifest as $index => $entry) {
        if (is_array($entry) && ($entry['mode'] ?? null) === 'protected_text') {
            $manifest[$index]['mode'] = ProtectedOcrAttemptService::MODE_OCR_TEXT;
        }
    }
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['manifest' => json_encode($manifest, JSON_THROW_ON_ERROR), 'accepted_at' => now(), 'updated_at' => now()]);
}

function protectedOcrAttemptFixture($test, string $key = 'ocr-attempt-message', bool $prepareArtifact = false): array
{
    $source = uploadProtectedChatAttachment($test, 'ocr-attempt-source-'.$key, protectedPdfContents([['text' => 'Synthetic OCR source']]));
    $prepared = protectedOcrAttemptPrepare($test, $key, [$source->id]);
    protectedOcrAttemptPromoteToOcrText($prepared['input_id']);
    $binding = protectedOcrAttemptBind($test, $prepared);
    $fresh = DB::table('chat_message_inputs')->where('id', $prepared['input_id'])->firstOrFail();
    $manifest = json_decode((string) $fresh->manifest, true, 64, JSON_THROW_ON_ERROR)[0];

    $fixture = [
        'source' => $source,
        'prepared' => $fresh,
        'manifest' => $manifest,
        'binding' => $binding,
        'proof' => [
            'project_id' => $test->project->id,
            'api_key_id' => $test->key->id,
            'workspace_id' => $test->workspace->id,
            'chat_id' => $test->chat->id,
            'input_id' => $fresh->id,
            'attachment_id' => $manifest['attachment_id'],
            'revision' => (int) $manifest['revision'],
            'original_sha256' => $manifest['sha256'],
            'original_bytes' => (int) $manifest['bytes'],
            'turn_id' => $fresh->turn_id,
            'claim_token' => $binding['claim_token'],
            'fence' => (int) $binding['fence'],
        ],
    ];
    if ($prepareArtifact) {
        $service = app(ProtectedOcrAttemptService::class);
        $attempt = $service->reserve($fixture['proof']);
        $service->prepareProviderArtifact(protectedOcrAttemptSubmission($test, $fixture['proof'], $attempt['attempt_id']), app(ProtectedOcrInputPreparer::class), app(ProtectedOcrProviderInput::class));
    }

    return $fixture;
}

function protectedOcrAttemptScope($test, string $attemptId): array
{
    return ['project_id' => $test->project->id, 'api_key_id' => $test->key->id, 'workspace_id' => $test->workspace->id, 'chat_id' => $test->chat->id, 'attempt_id' => $attemptId];
}

function protectedOcrAttemptSubmission($test, array $proof, string $attemptId): array
{
    return ['project_id' => $test->project->id, 'api_key_id' => $test->key->id, 'workspace_id' => $test->workspace->id, 'chat_id' => $test->chat->id, 'attempt_id' => $attemptId, 'turn_id' => $proof['turn_id'], 'claim_token' => $proof['claim_token'], 'fence' => $proof['fence']];
}

it('admits only an accepted in-scope ocr text pin with a live turn', function (): void {
    $fixture = protectedOcrAttemptFixture($this);
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    expect($attempt['status'])->toBe(ProtectedOcrAttemptService::STATUS_RESERVED)
        ->and($attempt['input_id'])->toBe($fixture['prepared']->id)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('turn_id'))->toBe($fixture['prepared']->turn_id)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('api_key_id'))->toBe($this->key->id)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('receipt_sealed'))->toBeNull();
});

it('denies reserve for a legacy protected snapshot without the ocr text marker', function (): void {
    $source = uploadProtectedChatAttachment($this, 'ocr-legacy-source', protectedPdfContents([['text' => 'Legacy source']]));
    $prepared = protectedOcrAttemptPrepare($this, 'ocr-legacy-message', [$source->id]);
    DB::table('chat_message_inputs')->where('id', $prepared['input_id'])->update(['accepted_at' => now(), 'updated_at' => now()]);
    $binding = protectedOcrAttemptBind($this, $prepared);
    $fresh = DB::table('chat_message_inputs')->where('id', $prepared['input_id'])->firstOrFail();
    $manifest = json_decode((string) $fresh->manifest, true, 64, JSON_THROW_ON_ERROR)[0];
    $proof = ['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'input_id' => $fresh->id, 'attachment_id' => $manifest['attachment_id'], 'revision' => (int) $manifest['revision'], 'original_sha256' => $manifest['sha256'], 'original_bytes' => (int) $manifest['bytes'], 'turn_id' => $fresh->turn_id, 'claim_token' => $binding['claim_token'], 'fence' => (int) $binding['fence']];
    try {
        app(ProtectedOcrAttemptService::class)->reserve($proof);
        $this->fail('A protected snapshot without ocr_text was admitted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
    expect(DB::table('chat_protected_ocr_attempts')->count())->toBe(0);
});

it('denies reserve for a native snapshot without protected preparation', function (): void {
    $source = uploadChatAttachment($this, 'ocr-native-source', 'Native source text');
    $prepared = app(MessagePreparation::class)->prepare(['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'message' => 'Read native', 'attachment_ids' => [$source->id], 'idempotency_key' => 'ocr-native-message']);
    DB::table('chat_message_inputs')->where('id', $prepared['input_id'])->update(['accepted_at' => now(), 'updated_at' => now()]);
    $binding = cronRunningTurn($this->workspace, $this->chat, $this->key->id, $prepared['turn_id']);
    DB::table('execution_turn_journal')->where('turn_id', $prepared['turn_id'])->update(['completion_payload' => json_encode(['anonymize' => true], JSON_THROW_ON_ERROR), 'lease_expires_at' => now()->addMinutes(2)]);
    $fresh = DB::table('chat_message_inputs')->where('id', $prepared['input_id'])->firstOrFail();
    $manifest = json_decode((string) $fresh->manifest, true, 64, JSON_THROW_ON_ERROR)[0];
    $proof = ['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'input_id' => $fresh->id, 'attachment_id' => $manifest['attachment_id'], 'revision' => (int) $manifest['revision'], 'original_sha256' => $manifest['sha256'], 'original_bytes' => (int) $manifest['bytes'], 'turn_id' => $fresh->turn_id, 'claim_token' => $binding['claim_token'], 'fence' => (int) $binding['fence']];
    try {
        app(ProtectedOcrAttemptService::class)->reserve($proof);
        $this->fail('A native snapshot was admitted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
    expect(DB::table('chat_protected_ocr_attempts')->count())->toBe(0);
});

it('denies reserve for an unaccepted input and for a mismatched pin', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-unaccepted-message');
    DB::table('chat_message_inputs')->where('id', $fixture['prepared']->id)->update(['accepted_at' => null]);
    try {
        app(ProtectedOcrAttemptService::class)->reserve($fixture['proof']);
        $this->fail('An unaccepted input was admitted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
    DB::table('chat_message_inputs')->where('id', $fixture['prepared']->id)->update(['accepted_at' => now()]);
    $mismatched = [...$fixture['proof'], 'original_sha256' => str_repeat('a', 64)];
    try {
        app(ProtectedOcrAttemptService::class)->reserve($mismatched);
        $this->fail('A mismatched pin was admitted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('attachment_checksum_mismatch')->and($error->status)->toBe(409);
    }
    expect(DB::table('chat_protected_ocr_attempts')->count())->toBe(0);
});

it('denies reserve for a revoked key and for an out-of-scope tenant', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-scope-message');
    $revoked = [...$fixture['proof']];
    DB::table('api_keys')->where('id', $this->key->id)->update(['revoked_at' => now()]);
    try {
        app(ProtectedOcrAttemptService::class)->reserve($revoked);
        $this->fail('A revoked key was admitted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('forbidden_scope')->and($error->status)->toBe(403);
    }
    DB::table('api_keys')->where('id', $this->key->id)->update(['revoked_at' => null]);
    $outOfScope = [...$fixture['proof'], 'workspace_id' => 'wsp_00000000000000000000000000'];
    try {
        app(ProtectedOcrAttemptService::class)->reserve($outOfScope);
        $this->fail('An out-of-scope tenant was admitted');
    } catch (WikiException $error) {
        expect(['protected_ocr_attempt_unavailable', 'missing_provenance'])->toContain($error->errorCode);
    }
    expect(DB::table('chat_protected_ocr_attempts')->count())->toBe(0);
});

it('denies reserve for a stale turn claim and for a missing private snapshot', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-stale-message');
    $stale = [...$fixture['proof'], 'fence' => 99];
    try {
        app(ProtectedOcrAttemptService::class)->reserve($stale);
        $this->fail('A stale claim was admitted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
    DB::table('execution_turn_journal')->where('turn_id', $fixture['prepared']->turn_id)->update(['lease_expires_at' => now()->subMinute()]);
    try {
        app(ProtectedOcrAttemptService::class)->reserve($fixture['proof']);
        $this->fail('An expired lease was admitted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
    DB::table('execution_turn_journal')->where('turn_id', $fixture['prepared']->turn_id)->update(['lease_expires_at' => now()->addMinutes(2)]);
    $private = json_decode((string) DB::table('chat_message_inputs')->where('id', $fixture['prepared']->id)->value('private_files'), true, 64, JSON_THROW_ON_ERROR);
    $private[0]['sha256'] = str_repeat('b', 64);
    DB::table('chat_message_inputs')->where('id', $fixture['prepared']->id)->update(['private_files' => json_encode($private, JSON_THROW_ON_ERROR)]);
    try {
        app(ProtectedOcrAttemptService::class)->reserve($fixture['proof']);
        $this->fail('A tampered private snapshot was admitted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('attachment_checksum_mismatch')->and($error->status)->toBe(409);
    }
    expect(DB::table('chat_protected_ocr_attempts')->count())->toBe(0);
});

it('reserves once and grants one submission across repeated scheduling', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-once-message', true);
    $service = app(ProtectedOcrAttemptService::class);
    $first = $service->reserve($fixture['proof']);
    $second = $service->reserve($fixture['proof']);
    expect($second['attempt_id'])->toBe($first['attempt_id'])->and(DB::table('chat_protected_ocr_attempts')->count())->toBe(1);
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $first['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED);
    $submitted = $service->markSubmitted(protectedOcrAttemptSubmission($this, $fixture['proof'], $first['attempt_id']));
    expect($submitted['status'])->toBe(ProtectedOcrAttemptService::STATUS_SUBMITTED);
    expect(AiInvocation::query()->where('attempt_id', $first['attempt_id'])->value('status'))->toBe('submitting');
    try {
        $service->markSubmitted(protectedOcrAttemptSubmission($this, $fixture['proof'], $first['attempt_id']));
        $this->fail('A second submission grant was issued');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_submission_already_consumed')->and($error->status)->toBe(409);
    }
    $replayed = $service->reserve($fixture['proof']);
    expect($replayed['attempt_id'])->toBe($first['attempt_id'])->and($replayed['status'])->toBe(ProtectedOcrAttemptService::STATUS_SUBMITTED);
    try {
        $service->markSubmitted(protectedOcrAttemptSubmission($this, $fixture['proof'], $first['attempt_id']));
        $this->fail('A replay after submission granted a new submission');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_submission_already_consumed');
    }
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $first['attempt_id'])->whereNotNull('submitted_at')->count())->toBe(1);
});

it('requires a live lease for the pre-submission mark', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-lease-message');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    DB::table('execution_turn_journal')->where('turn_id', $fixture['prepared']->turn_id)->update(['lease_expires_at' => now()->subMinute()]);
    try {
        $service->markSubmitted(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
        $this->fail('A submission without a live lease was granted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
    $row = DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->firstOrFail();
    expect($row->status)->toBe(ProtectedOcrAttemptService::STATUS_RESERVED)->and($row->submitted_at)->toBeNull();
});

it('stores an encrypted receipt with exact binding and opens it only in scope', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-receipt-message', true);
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $service->markSubmitted(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
    $receipt = protectedOcrAttemptReceipt();
    $stored = $service->storeReceipt(protectedOcrAttemptScope($this, $attempt['attempt_id']), $receipt);
    expect($stored['status'])->toBe(ProtectedOcrAttemptService::STATUS_COMPLETED);
    $row = DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->firstOrFail();
    expect($row->receipt_sealed)->toBeString()
        ->not->toContain('SYNTHETIC-OCR-TEXT-9f2e')
        ->not->toContain('synthetic-ocr-request-7c1d')
        ->not->toContain($fixture['manifest']['sha256']);
    expect($service->openReceipt(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id'])))->toBe($receipt);
    $replayed = $service->storeReceipt(protectedOcrAttemptScope($this, $attempt['attempt_id']), $receipt);
    expect($replayed)->toBe($stored)
        ->and($replayed['attempt_id'])->toBe($attempt['attempt_id'])
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('receipt_sealed'))->toBe($row->receipt_sealed);
    $divergent = [...$receipt, 'request_id' => 'synthetic-ocr-request-divergent'];
    $divergentReplay = $service->storeReceipt(protectedOcrAttemptScope($this, $attempt['attempt_id']), $divergent);
    expect($divergentReplay)->toBe($stored)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('receipt_sealed'))->toBe($row->receipt_sealed)
        ->and($service->openReceipt(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id'])))->toBe($receipt);
    try {
        $service->storeReceipt(protectedOcrAttemptScope($this, $attempt['attempt_id']), ['response' => $receipt['response']]);
        $this->fail('A malformed replay was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_receipt_invalid')->and($error->status)->toBe(503);
    }
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('receipt_sealed'))->toBe($row->receipt_sealed);
});

it('refuses receipt storage before submission and for a mismatched attempt', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-early-receipt-message');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    try {
        $service->storeReceipt(protectedOcrAttemptScope($this, $attempt['attempt_id']), protectedOcrAttemptReceipt());
        $this->fail('A receipt before submission was stored');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_conflict')->and($error->status)->toBe(409);
    }
    try {
        $service->openReceipt(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
        $this->fail('An unstored receipt was opened');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_receipt_unavailable')->and($error->status)->toBe(404);
    }
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED);
});

it('allows late receipt capture without returning plaintext and denies openReceipt with 404 after turn ends even with a live key', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-reconcile-message', true);
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $service->markSubmitted(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
    DB::table('execution_turn_journal')->where('turn_id', $fixture['prepared']->turn_id)->update(['status' => 'cancelled', 'lease_expires_at' => now()->subMinute(), 'finished_at' => now()]);
    $stored = $service->storeReceipt(protectedOcrAttemptScope($this, $attempt['attempt_id']), protectedOcrAttemptReceipt());
    expect($stored['status'])->toBe(ProtectedOcrAttemptService::STATUS_COMPLETED)
        ->and($stored)->not->toHaveKeys(['receipt_sealed', 'response', 'request_id'])
        ->and(json_encode($stored, JSON_THROW_ON_ERROR))
        ->not->toContain('SYNTHETIC-OCR-TEXT-9f2e')
        ->not->toContain('synthetic-ocr-request-7c1d')
        ->and(DB::table('api_keys')->where('id', $this->key->id)->value('revoked_at'))->toBeNull();
    try {
        $service->openReceipt(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
        $this->fail('Receipt was opened after a cancelled turn');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
    DB::table('execution_turn_journal')->where('turn_id', $fixture['prepared']->turn_id)->update(['status' => 'completed', 'lease_expires_at' => now()->addMinutes(2), 'finished_at' => now()]);
    try {
        $service->openReceipt(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
        $this->fail('Receipt was opened after a completed turn with a live key');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
});

it('does not release text on an inactive actor or expired input', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-release-message', true);
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $service->markSubmitted(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
    $service->storeReceipt(protectedOcrAttemptScope($this, $attempt['attempt_id']), protectedOcrAttemptReceipt());
    DB::table('api_keys')->where('id', $this->key->id)->update(['revoked_at' => now()]);
    try {
        $service->openReceipt(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
        $this->fail('Text was released for a revoked key');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('forbidden_scope')->and($error->status)->toBe(403);
    }
    DB::table('api_keys')->where('id', $this->key->id)->update(['revoked_at' => null]);
    DB::table('chat_message_inputs')->where('id', $fixture['prepared']->id)->update(['accepted_at' => now()->subDays(30)]);
    try {
        $service->openReceipt(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
        $this->fail('Text was released for an expired input');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
});

it('rejects a tampered receipt and a cross-attempt open', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-tamper-message', true);
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $service->markSubmitted(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
    $service->storeReceipt(protectedOcrAttemptScope($this, $attempt['attempt_id']), protectedOcrAttemptReceipt());
    $sealed = (string) DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('receipt_sealed');
    $tampered = $sealed;
    $position = intdiv(strlen($tampered), 2);
    $tampered[$position] = $tampered[$position] === 'A' ? 'B' : 'A';
    DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->update(['receipt_sealed' => $tampered]);
    try {
        $service->openReceipt(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
        $this->fail('A tampered receipt was opened');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_receipt_invalid')->and($error->status)->toBe(503);
    }
    DB::table('execution_turn_journal')->where('turn_id', $fixture['prepared']->turn_id)->update(['status' => 'completed', 'finished_at' => now()]);
    $first = protectedOcrAttemptFixture($this, 'ocr-cross-first', true);
    $firstAttempt = $service->reserve($first['proof']);
    $service->markSubmitted(protectedOcrAttemptSubmission($this, $first['proof'], $firstAttempt['attempt_id']));
    $service->storeReceipt(protectedOcrAttemptScope($this, $firstAttempt['attempt_id']), protectedOcrAttemptReceipt());
    DB::table('execution_turn_journal')->where('turn_id', $first['prepared']->turn_id)->update(['status' => 'completed', 'finished_at' => now()]);
    $second = protectedOcrAttemptFixture($this, 'ocr-cross-second', true);
    $secondAttempt = $service->reserve($second['proof']);
    $service->markSubmitted(protectedOcrAttemptSubmission($this, $second['proof'], $secondAttempt['attempt_id']));
    $secondReceipt = [...protectedOcrAttemptReceipt(), 'request_id' => 'synthetic-ocr-request-other'];
    $service->storeReceipt(protectedOcrAttemptScope($this, $secondAttempt['attempt_id']), $secondReceipt);
    $firstSealed = (string) DB::table('chat_protected_ocr_attempts')->where('id', $firstAttempt['attempt_id'])->value('receipt_sealed');
    $secondSealed = (string) DB::table('chat_protected_ocr_attempts')->where('id', $secondAttempt['attempt_id'])->value('receipt_sealed');
    DB::table('chat_protected_ocr_attempts')->where('id', $secondAttempt['attempt_id'])->update(['receipt_sealed' => $firstSealed]);
    try {
        $service->openReceipt(protectedOcrAttemptSubmission($this, $second['proof'], $secondAttempt['attempt_id']));
        $this->fail('A cross-attempt receipt was opened');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_receipt_invalid')->and($error->status)->toBe(503);
    }
    expect($firstSealed)->not->toBe($secondSealed);
});

it('denies reads at the exact expiry boundary and prunes ciphertext while keeping dedup', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-ttl-message', true);
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $service->markSubmitted(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
    $service->storeReceipt(protectedOcrAttemptScope($this, $attempt['attempt_id']), protectedOcrAttemptReceipt());
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('receipt_sealed'))->not->toBeNull();
    DB::table('chat_message_inputs')->where('id', $fixture['prepared']->id)->update(['accepted_at' => DB::raw("clock_timestamp() - INTERVAL '14 days'")]);
    DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->update(['expires_at' => DB::raw(DB::getDriverName() === 'pgsql' ? "date_trunc('second', clock_timestamp())" : 'CURRENT_TIMESTAMP')]);
    try {
        $service->openReceipt(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
        $this->fail('Text was released at the exact expiry boundary');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
    expect($service->pruneExpired())->toBe(1);
    $row = DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->firstOrFail();
    expect($row->receipt_sealed)->toBeNull()->and($row->status)->toBe(ProtectedOcrAttemptService::STATUS_COMPLETED);
    DB::table('chat_message_inputs')->where('id', $fixture['prepared']->id)->update(['accepted_at' => now()]);
    DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->update(['expires_at' => now()->addDay()]);
    expect($service->reserve($fixture['proof'])['attempt_id'])->toBe($attempt['attempt_id']);
    try {
        $service->openReceipt(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
        $this->fail('Pruned ciphertext was opened');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_receipt_unavailable')->and($error->status)->toBe(404);
    }
});

it('prunes expired receipts through the cleanup command while keeping dedup rows', function (): void {
    $service = app(ProtectedOcrAttemptService::class);
    $expiredFixture = protectedOcrAttemptFixture($this, 'ocr-command-expired-message', true);
    $expiredAttempt = $service->reserve($expiredFixture['proof']);
    $service->markSubmitted(protectedOcrAttemptSubmission($this, $expiredFixture['proof'], $expiredAttempt['attempt_id']));
    $service->storeReceipt(protectedOcrAttemptScope($this, $expiredAttempt['attempt_id']), protectedOcrAttemptReceipt());
    DB::table('execution_turn_journal')->where('turn_id', $expiredFixture['prepared']->turn_id)->update(['status' => 'completed', 'finished_at' => now()]);
    $freshFixture = protectedOcrAttemptFixture($this, 'ocr-command-fresh-message', true);
    $freshAttempt = $service->reserve($freshFixture['proof']);
    $service->markSubmitted(protectedOcrAttemptSubmission($this, $freshFixture['proof'], $freshAttempt['attempt_id']));
    $service->storeReceipt(protectedOcrAttemptScope($this, $freshAttempt['attempt_id']), protectedOcrAttemptReceipt());
    $freshSealed = (string) DB::table('chat_protected_ocr_attempts')->where('id', $freshAttempt['attempt_id'])->value('receipt_sealed');
    DB::table('chat_protected_ocr_attempts')->where('id', $expiredAttempt['attempt_id'])->update(['expires_at' => now()->subMinute()]);
    DB::table('chat_protected_ocr_attempts')->where('id', $freshAttempt['attempt_id'])->update(['expires_at' => now()->addHour()]);
    $this->artisan('chat-attachments:cleanup')->assertSuccessful();
    $expiredRow = DB::table('chat_protected_ocr_attempts')->where('id', $expiredAttempt['attempt_id'])->firstOrFail();
    expect($expiredRow->receipt_sealed)->toBeNull()
        ->and($expiredRow->status)->toBe(ProtectedOcrAttemptService::STATUS_COMPLETED)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $freshAttempt['attempt_id'])->value('receipt_sealed'))->toBe($freshSealed)
        ->and(DB::table('chat_protected_ocr_attempts')->count())->toBe(2);
});

it('denies markSubmitted when source revision drifts immediately before mark', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-rev-drift-message');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    DB::table('chat_attachments')->where('id', $fixture['source']->id)->update(['source_revision' => $fixture['proof']['revision'] + 1]);
    try {
        $service->markSubmitted(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
        $this->fail('markSubmitted succeeded after source revision drift');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
    $row = DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->firstOrFail();
    expect($row->status)->toBe(ProtectedOcrAttemptService::STATUS_RESERVED)->and($row->submitted_at)->toBeNull();
});

it('denies markSubmitted and openReceipt for stale fence, out-of-scope access, and expiry', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-guard-matrix-message', true);
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $submission = protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']);
    try {
        $service->markSubmitted([...$submission, 'fence' => $fixture['proof']['fence'] + 1]);
        $this->fail('markSubmitted accepted a stale fence');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
    try {
        $service->markSubmitted([...$submission, 'workspace_id' => 'wsp_00000000000000000000000000']);
        $this->fail('markSubmitted accepted an out-of-scope workspace');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
    DB::table('api_keys')->where('id', $this->key->id)->update(['revoked_at' => now()]);
    try {
        $service->markSubmitted($submission);
        $this->fail('markSubmitted accepted a revoked key');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('forbidden_scope')->and($error->status)->toBe(403);
    }
    DB::table('api_keys')->where('id', $this->key->id)->update(['revoked_at' => null]);
    $originalAttemptExpires = DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('expires_at');
    DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->update(['expires_at' => now()->subMinute()]);
    try {
        $service->markSubmitted($submission);
        $this->fail('markSubmitted accepted an expired attempt');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
    DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->update(['expires_at' => $originalAttemptExpires]);
    $service->markSubmitted($submission);
    $service->storeReceipt(protectedOcrAttemptScope($this, $attempt['attempt_id']), protectedOcrAttemptReceipt());
    try {
        $service->openReceipt([...$submission, 'fence' => $fixture['proof']['fence'] + 1]);
        $this->fail('openReceipt accepted a stale fence');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
    try {
        $service->openReceipt([...$submission, 'workspace_id' => 'wsp_00000000000000000000000000']);
        $this->fail('openReceipt accepted an out-of-scope workspace');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
    DB::table('chat_attachments')->where('id', $fixture['source']->id)->update(['expires_at' => now()->subMinute()]);
    try {
        $service->openReceipt($submission);
        $this->fail('openReceipt accepted an expired source attachment');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
});

it('rejects duplicate markSubmitted even after receipt completion', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-no-dup-mark-message', true);
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $submission = protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']);
    $service->markSubmitted($submission);
    $submittedAt = DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('submitted_at');
    $service->storeReceipt(protectedOcrAttemptScope($this, $attempt['attempt_id']), protectedOcrAttemptReceipt());
    try {
        $service->markSubmitted($submission);
        $this->fail('markSubmitted succeeded after receipt completion');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_submission_already_consumed')->and($error->status)->toBe(409);
    }
    $row = DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->firstOrFail();
    expect($row->status)->toBe(ProtectedOcrAttemptService::STATUS_COMPLETED)->and($row->submitted_at)->toBe($submittedAt);
});

it('removes attempt state with its accepted input owner', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-cleanup-message');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->exists())->toBeTrue();
    DB::table('chat_message_inputs')->where('id', $fixture['prepared']->id)->delete();
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->exists())->toBeFalse();
});

it('denies grant and disclosure for an expired api key', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-expired-key-message', true);
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $submission = protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']);
    DB::table('api_keys')->where('id', $this->key->id)->update(['expires_at' => now()->subMinute()]);
    try {
        $service->markSubmitted($submission);
        $this->fail('A submission grant was issued for an expired key');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('forbidden_scope')->and($error->status)->toBe(403);
    }
    $row = DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->firstOrFail();
    expect($row->status)->toBe(ProtectedOcrAttemptService::STATUS_RESERVED)->and($row->submitted_at)->toBeNull();
    DB::table('api_keys')->where('id', $this->key->id)->update(['expires_at' => null]);
    $service->markSubmitted($submission);
    $service->storeReceipt(protectedOcrAttemptScope($this, $attempt['attempt_id']), protectedOcrAttemptReceipt());
    DB::table('api_keys')->where('id', $this->key->id)->update(['expires_at' => now()->subMinute()]);
    try {
        $service->openReceipt($submission);
        $this->fail('Text was released for an expired key');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('forbidden_scope')->and($error->status)->toBe(403);
    }
});

it('denies receipt storage after the attempt deadline without writing ciphertext', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-store-deadline-message', true);
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $service->markSubmitted(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
    DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->update(['expires_at' => now()->subMinute()]);
    try {
        $service->storeReceipt(protectedOcrAttemptScope($this, $attempt['attempt_id']), protectedOcrAttemptReceipt());
        $this->fail('A receipt was stored after the attempt deadline');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
    $row = DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->firstOrFail();
    expect($row->status)->toBe(ProtectedOcrAttemptService::STATUS_SUBMITTED)->and($row->receipt_sealed)->toBeNull()->and($row->completed_at)->toBeNull();
});

it('creates the attempt table with the input attachment dedup key and guards rollback', function (): void {
    expect(Schema::hasTable('chat_protected_ocr_attempts'))->toBeTrue();
    foreach (['id', 'project_id', 'workspace_id', 'chat_id', 'input_id', 'attachment_id', 'revision', 'original_sha256', 'original_bytes', 'turn_id', 'api_key_id', 'status', 'submitted_at', 'completed_at', 'receipt_sealed', 'expires_at', 'created_at', 'updated_at'] as $column) {
        expect(Schema::hasColumn('chat_protected_ocr_attempts', $column))->toBeTrue($column.' is missing');
    }
    $migration = require database_path('migrations/2026_11_08_000001_create_chat_protected_ocr_attempts.php');
    $fixture = protectedOcrAttemptFixture($this, 'migration-guard-message');
    $service = app(ProtectedOcrAttemptService::class);
    $service->reserve($fixture['proof']);
    expect(fn () => $migration->down())->toThrow(RuntimeException::class);
    expect(Schema::hasTable('chat_protected_ocr_attempts'))->toBeTrue();
    expect(DB::table('chat_protected_ocr_attempts')->count())->toBe(1);
});

function protectedOcrPreparerDocxBytes(): string
{
    $path = tempnam(sys_get_temp_dir(), 'protected-ocr-docx-');
    if ($path === false) {
        throw new RuntimeException('Unable to create DOCX fixture');
    }
    $archive = new ZipArchive;
    if ($archive->open($path, ZipArchive::OVERWRITE) !== true) {
        unlink($path);
        throw new RuntimeException('Unable to create DOCX fixture');
    }
    $archive->addFromString('[Content_Types].xml', '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>');
    $archive->addFromString('word/document.xml', '<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Synthetic DOCX text</w:t></w:r></w:p></w:body></w:document>');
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

function protectedOcrPreparerXlsxBytes(): string
{
    $path = tempnam(sys_get_temp_dir(), 'protected-ocr-xlsx-');
    if ($path === false) {
        throw new RuntimeException('Unable to create XLSX fixture');
    }
    $archive = new ZipArchive;
    if ($archive->open($path, ZipArchive::OVERWRITE) !== true) {
        unlink($path);
        throw new RuntimeException('Unable to create XLSX fixture');
    }
    $archive->addFromString('[Content_Types].xml', '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/></Types>');
    $archive->addFromString('xl/workbook.xml', '<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets></workbook>');
    $archive->addFromString('xl/_rels/workbook.xml.rels', '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>');
    $archive->addFromString('xl/worksheets/sheet1.xml', '<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>Synthetic XLSX text</t></is></c></row></sheetData></worksheet>');
    $archive->close();
    try {
        $contents = file_get_contents($path);
    } finally {
        unlink($path);
    }
    if ($contents === false) {
        throw new RuntimeException('Unable to read XLSX fixture');
    }

    return $contents;
}

function protectedOcrPreparerPrivateEntry(string $inputId, string $attachmentId): array
{
    $row = DB::table('chat_message_inputs')->where('id', $inputId)->firstOrFail();
    $private = json_decode((string) ($row->private_files ?? '[]'), true, 64, JSON_THROW_ON_ERROR);
    foreach ($private as $entry) {
        if (is_array($entry) && ($entry['attachment_id'] ?? null) === $attachmentId) {
            return $entry;
        }
    }
    throw new RuntimeException('private entry was not found');
}

function protectedOcrPreparerMutateToFormat(array $fixture, string $bytes, string $format, string $mime): array
{
    $sha = hash('sha256', $bytes);
    $size = strlen($bytes);
    $source = $fixture['source'];
    $inputId = $fixture['prepared']->id;
    $sourceId = $source->id;
    $row = DB::table('chat_message_inputs')->where('id', $inputId)->firstOrFail();
    $manifest = json_decode((string) $row->manifest, true, 64, JSON_THROW_ON_ERROR);
    $private = json_decode((string) ($row->private_files ?? '[]'), true, 64, JSON_THROW_ON_ERROR);
    foreach ($manifest as $index => $entry) {
        if (is_array($entry) && ($entry['attachment_id'] ?? null) === $sourceId) {
            $manifest[$index]['sha256'] = $sha;
            $manifest[$index]['bytes'] = $size;
            $manifest[$index]['mime_type'] = $mime;
        }
    }
    foreach ($private as $index => $entry) {
        if (is_array($entry) && ($entry['attachment_id'] ?? null) === $sourceId) {
            $private[$index]['sha256'] = $sha;
            $private[$index]['bytes'] = $size;
            $private[$index]['mime_type'] = $mime;
            Storage::disk($entry['storage_disk'])->put($entry['storage_key'], $bytes);
        }
    }
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['manifest' => json_encode($manifest, JSON_THROW_ON_ERROR), 'private_files' => json_encode($private, JSON_THROW_ON_ERROR), 'updated_at' => now()]);
    Storage::disk($source->storage_disk)->put($source->storage_key, $bytes);
    $metadata = is_array($source->metadata) ? $source->metadata : [];
    $metadata['format'] = $format;
    $metadata['mime_type'] = $mime;
    $source->update(['original_sha256' => $sha, 'byte_size' => $size, 'mime_type' => $mime, 'metadata' => $metadata]);
    $proof = $fixture['proof'];
    $proof['original_sha256'] = $sha;
    $proof['original_bytes'] = $size;

    return $proof;
}

function protectedOcrPreparerTempCount(): int
{
    $paths = glob(sys_get_temp_dir().'/wiki-conversion-*');

    return $paths === false ? 0 : count($paths);
}

function protectedOcrPreparerExpectConversionFailure(callable $callback, array $reasons): void
{
    try {
        $callback();
    } catch (ConversionException $error) {
        expect($reasons)->toContain($error->reason);

        return;
    }
    throw new RuntimeException('conversion failure was not thrown');
}

it('prepares a verified PDF from the private snapshot without external calls', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-preparer-pdf-message');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $submission = protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']);
    $before = protectedOcrPreparerTempCount();
    $document = app(ProtectedOcrInputPreparer::class)->prepare($submission);
    try {
        expect(is_file($document->path))->toBeTrue()
            ->and(file_get_contents($document->path, false, null, 0, 5))->toBe('%PDF-')
            ->and($document->metadata['attempt_id'])->toBe($attempt['attempt_id'])
            ->and($document->metadata['revision'])->toBe((int) $attempt['revision'])
            ->and($document->metadata['input_id'])->toBe($fixture['prepared']->id)
            ->and($document->metadata['attachment_id'])->toBe($fixture['manifest']['attachment_id'])
            ->and($document->metadata['original_sha256'])->toBe($fixture['manifest']['sha256'])
            ->and($document->metadata['original_bytes'])->toBe((int) $fixture['manifest']['bytes'])
            ->and($document->metadata['source_sha256'])->toBe($fixture['manifest']['sha256'])
            ->and($document->metadata['prepared_sha256'])->toBe($document->checksum())
            ->and($document->metadata['prepared_bytes'])->toBe($document->bytes())
            ->and($document->metadata['prepared_sha256'])->toBe($fixture['manifest']['sha256'])
            ->and($document->metadata['prepared_bytes'])->toBe((int) $fixture['manifest']['bytes'])
            ->and($document->metadata['provider_format'])->toBe('pdf')
            ->and($document->metadata['provider_mime_type'])->toBe('application/pdf')
            ->and($document->metadata['format'])->toBe('pdf')
            ->and($document->metadata['mime_type'])->toBe('application/pdf')
            ->and($document->metadata['pages'])->toBe(1)
            ->and($document->metadata['expected_pages'])->toBe(1)
            ->and($document->metadata)->not->toHaveKeys(['url', 'temporary_url', 'data_base64'])
            ->and(json_encode($document->metadata, JSON_THROW_ON_ERROR))->not->toContain('Synthetic OCR source');
        expect(protectedOcrPreparerTempCount())->toBe($before + 1);
        $private = protectedOcrPreparerPrivateEntry($fixture['prepared']->id, $fixture['manifest']['attachment_id']);
        expect(hash('sha256', Storage::disk($private['storage_disk'])->get($private['storage_key'])))->toBe($fixture['manifest']['sha256']);
        Http::assertNothingSent();
    } finally {
        $document->remove();
    }
    expect(protectedOcrPreparerTempCount())->toBe($before);
});

it('prepares a scanned PDF for the provider', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-preparer-scan-message');
    $scan = protectedPdfContents([['image' => true]]);
    $proof = protectedOcrPreparerMutateToFormat($fixture, $scan, 'pdf', 'application/pdf');
    $attempt = app(ProtectedOcrAttemptService::class)->reserve($proof);
    $document = app(ProtectedOcrInputPreparer::class)->prepare(protectedOcrAttemptSubmission($this, $proof, $attempt['attempt_id']));
    try {
        expect(file_get_contents($document->path, false, null, 0, 5))->toBe('%PDF-')
            ->and($document->metadata['pages'])->toBe(1)
            ->and($document->metadata['prepared_sha256'])->toBe(hash('sha256', $scan));
    } finally {
        $document->remove();
    }
});

it('prepares DOCX as a validated rendered PDF while retaining the original DOCX', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-preparer-docx-message');
    $bytes = protectedOcrPreparerDocxBytes();
    $proof = protectedOcrPreparerMutateToFormat($fixture, $bytes, 'docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document');
    $attempt = app(ProtectedOcrAttemptService::class)->reserve($proof);
    $submission = protectedOcrAttemptSubmission($this, $proof, $attempt['attempt_id']);
    $before = protectedOcrPreparerTempCount();
    $document = app(ProtectedOcrInputPreparer::class)->prepare($submission);
    try {
        expect(file_get_contents($document->path, false, null, 0, 5))->toBe('%PDF-')
            ->and($document->checksum())->toBe(hash('sha256', file_get_contents($document->path)))
            ->and($document->metadata['prepared_sha256'])->toBe($document->checksum())
            ->and($document->metadata['prepared_sha256'])->not->toBe(hash('sha256', $bytes))
            ->and($document->metadata['prepared_bytes'])->toBe($document->bytes())
            ->and($document->metadata['prepared_kind'])->toBe('docx_pdf')
            ->and($document->metadata['source_format'])->toBe('docx')
            ->and($document->metadata['source_mime_type'])->toBe('application/vnd.openxmlformats-officedocument.wordprocessingml.document')
            ->and($document->metadata['provider_format'])->toBe('pdf')
            ->and($document->metadata['provider_mime_type'])->toBe('application/pdf')
            ->and($document->metadata['format'])->toBe('pdf')
            ->and($document->metadata['mime_type'])->toBe('application/pdf')
            ->and($document->metadata['source_sha256'])->toBe(hash('sha256', $bytes))
            ->and($document->metadata['source_bytes'])->toBe(strlen($bytes))
            ->and($document->metadata['original_sha256'])->toBe(hash('sha256', $bytes))
            ->and($document->metadata['original_bytes'])->toBe(strlen($bytes))
            ->and($document->metadata['attempt_id'])->toBe($attempt['attempt_id'])
            ->and($document->metadata['pages'])->toBeGreaterThanOrEqual(1)
            ->and($document->metadata['expected_pages'])->toBe($document->metadata['pages'])
            ->and($document->metadata)->not->toHaveKeys(['url', 'temporary_url', 'data_base64'])
            ->and(json_encode($document->metadata, JSON_THROW_ON_ERROR))->not->toContain('Synthetic DOCX text');
        expect(protectedOcrPreparerTempCount())->toBe($before + 1);
        $private = protectedOcrPreparerPrivateEntry($fixture['prepared']->id, $fixture['manifest']['attachment_id']);
        expect(Storage::disk($private['storage_disk'])->get($private['storage_key']))->toBe($bytes);
        Http::assertNothingSent();
    } finally {
        $document->remove();
    }
    expect(protectedOcrPreparerTempCount())->toBe($before);
    $stored = app(ProtectedOcrAttemptService::class)->prepareProviderArtifact($submission, app(ProtectedOcrInputPreparer::class), app(ProtectedOcrProviderInput::class));
    $storedAgain = app(ProtectedOcrAttemptService::class)->prepareProviderArtifact($submission, app(ProtectedOcrInputPreparer::class), app(ProtectedOcrProviderInput::class));
    $row = DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->firstOrFail();
    $disk = DB::table('chat_protected_ocr_provider_objects')->where('attempt_id', $attempt['attempt_id'])->value('storage_disk');
    $providerBytes = Storage::disk($disk)->get($row->prepared_storage_key);
    expect($storedAgain['prepared_storage_key'])->toBe($stored['prepared_storage_key'])
        ->and($row->prepared_kind)->toBe('docx_pdf')
        ->and($row->prepared_source_format)->toBe('docx')
        ->and($row->prepared_sha256)->toBe(hash('sha256', $providerBytes))
        ->and($row->prepared_sha256)->not->toBe(hash('sha256', $bytes))
        ->and((int) $row->prepared_pages)->toBeGreaterThanOrEqual(1)
        ->and((int) $row->prepared_bytes)->toBe(strlen($providerBytes))
        ->and(str_starts_with($providerBytes, '%PDF-'))->toBeTrue();
    Http::assertNothingSent();
});

it('prepares CSV and XLSX to PDF through the spreadsheet preparer', function (): void {
    $csvFixture = protectedOcrAttemptFixture($this, 'ocr-preparer-csv-message');
    $csvBytes = "a;b\nc;d\n";
    $csvProof = protectedOcrPreparerMutateToFormat($csvFixture, $csvBytes, 'csv', 'text/csv');
    $csvAttempt = app(ProtectedOcrAttemptService::class)->reserve($csvProof);
    $csvDocument = app(ProtectedOcrInputPreparer::class)->prepare(protectedOcrAttemptSubmission($this, $csvProof, $csvAttempt['attempt_id']));
    try {
        expect(file_get_contents($csvDocument->path, false, null, 0, 5))->toBe('%PDF-')
            ->and($csvDocument->metadata['prepared_kind'])->toBe('spreadsheet_pdf')
            ->and($csvDocument->metadata['source_format'])->toBe('csv')
            ->and($csvDocument->metadata['provider_format'])->toBe('pdf')
            ->and($csvDocument->metadata['provider_mime_type'])->toBe('application/pdf')
            ->and($csvDocument->metadata['format'])->toBe('pdf')
            ->and($csvDocument->metadata['mime_type'])->toBe('application/pdf')
            ->and($csvDocument->metadata['source_sha256'])->toBe(hash('sha256', $csvBytes))
            ->and($csvDocument->metadata['source_bytes'])->toBe(strlen($csvBytes))
            ->and($csvDocument->metadata['original_sha256'])->toBe(hash('sha256', $csvBytes))
            ->and($csvDocument->metadata['attempt_id'])->toBe($csvAttempt['attempt_id'])
            ->and($csvDocument->metadata['pages'])->toBeGreaterThanOrEqual(1)
            ->and($csvDocument->metadata)->not->toHaveKeys(['kind', 'delimiter', 'delimiter_source', 'row_count', 'column_counts', 'ragged_rows', 'sheet_count', 'cell_count', 'converter'])
            ->and(json_encode($csvDocument->metadata, JSON_THROW_ON_ERROR))->not->toContain('a;b')->not->toContain('c;d');
    } finally {
        $csvDocument->remove();
    }
    DB::table('execution_turn_journal')->where('turn_id', $csvFixture['prepared']->turn_id)->update(['status' => 'completed', 'finished_at' => now()]);
    $xlsxFixture = protectedOcrAttemptFixture($this, 'ocr-preparer-xlsx-message');
    $xlsxBytes = protectedOcrPreparerXlsxBytes();
    $xlsxProof = protectedOcrPreparerMutateToFormat($xlsxFixture, $xlsxBytes, 'xlsx', 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet');
    $xlsxAttempt = app(ProtectedOcrAttemptService::class)->reserve($xlsxProof);
    $xlsxDocument = app(ProtectedOcrInputPreparer::class)->prepare(protectedOcrAttemptSubmission($this, $xlsxProof, $xlsxAttempt['attempt_id']));
    try {
        expect(file_get_contents($xlsxDocument->path, false, null, 0, 5))->toBe('%PDF-')
            ->and($xlsxDocument->metadata['prepared_kind'])->toBe('spreadsheet_pdf')
            ->and($xlsxDocument->metadata['source_format'])->toBe('xlsx')
            ->and($xlsxDocument->metadata['provider_format'])->toBe('pdf')
            ->and($xlsxDocument->metadata['provider_mime_type'])->toBe('application/pdf')
            ->and($xlsxDocument->metadata['format'])->toBe('pdf')
            ->and($xlsxDocument->metadata['mime_type'])->toBe('application/pdf')
            ->and($xlsxDocument->metadata['source_sha256'])->toBe(hash('sha256', $xlsxBytes))
            ->and($xlsxDocument->metadata['source_bytes'])->toBe(strlen($xlsxBytes))
            ->and($xlsxDocument->metadata['attempt_id'])->toBe($xlsxAttempt['attempt_id'])
            ->and($xlsxDocument->metadata['pages'])->toBeGreaterThanOrEqual(1)
            ->and($xlsxDocument->metadata)->not->toHaveKeys(['kind', 'delimiter', 'delimiter_source', 'row_count', 'column_counts', 'ragged_rows', 'sheet_count', 'cell_count', 'converter'])
            ->and(json_encode($xlsxDocument->metadata, JSON_THROW_ON_ERROR))->not->toContain('Synthetic XLSX text');
    } finally {
        $xlsxDocument->remove();
    }
    Http::assertNothingSent();
});

it('fails preparation for wrong missing or versioned private object without leaving temps', function (): void {
    $wrongFixture = protectedOcrAttemptFixture($this, 'ocr-preparer-wrong-message');
    $wrongAttempt = app(ProtectedOcrAttemptService::class)->reserve($wrongFixture['proof']);
    $wrongSubmission = protectedOcrAttemptSubmission($this, $wrongFixture['proof'], $wrongAttempt['attempt_id']);
    $wrongPrivate = protectedOcrPreparerPrivateEntry($wrongFixture['prepared']->id, $wrongFixture['manifest']['attachment_id']);
    Storage::disk($wrongPrivate['storage_disk'])->put($wrongPrivate['storage_key'], str_repeat('w', (int) $wrongFixture['manifest']['bytes']));
    $beforeWrong = protectedOcrPreparerTempCount();
    protectedOcrPreparerExpectConversionFailure(fn () => app(ProtectedOcrInputPreparer::class)->prepare($wrongSubmission), ['original_checksum_mismatch', 'original_size_mismatch']);
    expect(protectedOcrPreparerTempCount())->toBe($beforeWrong);
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $wrongAttempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED);
    DB::table('execution_turn_journal')->where('turn_id', $wrongFixture['prepared']->turn_id)->update(['status' => 'completed', 'finished_at' => now()]);

    $missingFixture = protectedOcrAttemptFixture($this, 'ocr-preparer-missing-message');
    $missingAttempt = app(ProtectedOcrAttemptService::class)->reserve($missingFixture['proof']);
    $missingSubmission = protectedOcrAttemptSubmission($this, $missingFixture['proof'], $missingAttempt['attempt_id']);
    $missingPrivate = protectedOcrPreparerPrivateEntry($missingFixture['prepared']->id, $missingFixture['manifest']['attachment_id']);
    Storage::disk($missingPrivate['storage_disk'])->delete($missingPrivate['storage_key']);
    $beforeMissing = protectedOcrPreparerTempCount();
    protectedOcrPreparerExpectConversionFailure(fn () => app(ProtectedOcrInputPreparer::class)->prepare($missingSubmission), ['original_storage_unavailable', 'original_unavailable', 'original_size_mismatch', 'original_checksum_mismatch']);
    expect(protectedOcrPreparerTempCount())->toBe($beforeMissing);
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $missingAttempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED);
    DB::table('execution_turn_journal')->where('turn_id', $missingFixture['prepared']->turn_id)->update(['status' => 'completed', 'finished_at' => now()]);

    $versionedFixture = protectedOcrAttemptFixture($this, 'ocr-preparer-versioned-message');
    $versionedAttempt = app(ProtectedOcrAttemptService::class)->reserve($versionedFixture['proof']);
    $versionedSubmission = protectedOcrAttemptSubmission($this, $versionedFixture['proof'], $versionedAttempt['attempt_id']);
    $row = DB::table('chat_message_inputs')->where('id', $versionedFixture['prepared']->id)->firstOrFail();
    $private = json_decode((string) ($row->private_files ?? '[]'), true, 64, JSON_THROW_ON_ERROR);
    foreach ($private as $index => $entry) {
        if (is_array($entry) && ($entry['attachment_id'] ?? null) === $versionedFixture['manifest']['attachment_id']) {
            $private[$index]['storage_version_id'] = 'ver_fixture';
        }
    }
    DB::table('chat_message_inputs')->where('id', $versionedFixture['prepared']->id)->update(['private_files' => json_encode($private, JSON_THROW_ON_ERROR)]);
    $beforeVersioned = protectedOcrPreparerTempCount();
    protectedOcrPreparerExpectConversionFailure(fn () => app(ProtectedOcrInputPreparer::class)->prepare($versionedSubmission), ['original_storage_unavailable', 'original_unavailable']);
    expect(protectedOcrPreparerTempCount())->toBe($beforeVersioned);
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $versionedAttempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED);
});

it('stages from private snapshot even when mutable upload object diverges', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-preparer-nomix-message');
    $attempt = app(ProtectedOcrAttemptService::class)->reserve($fixture['proof']);
    $original = Storage::disk($fixture['source']->storage_disk)->get($fixture['source']->storage_key);
    expect(hash('sha256', $original))->toBe($fixture['manifest']['sha256']);
    Storage::disk($fixture['source']->storage_disk)->put($fixture['source']->storage_key, str_repeat('d', strlen($original)));
    $document = app(ProtectedOcrInputPreparer::class)->prepare(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']));
    try {
        expect($document->checksum())->toBe($fixture['manifest']['sha256'])
            ->and(hash('sha256', Storage::disk($fixture['source']->storage_disk)->get($fixture['source']->storage_key)))->not->toBe($fixture['manifest']['sha256']);
    } finally {
        $document->remove();
    }
});

it('rejects unsupported kinds and denies preparation outside the reserved attempt', function (): void {
    $unsupportedFixture = protectedOcrAttemptFixture($this, 'ocr-preparer-unsupported-message');
    $unsupportedProof = protectedOcrPreparerMutateToFormat($unsupportedFixture, 'synthetic plain text', 'txt', 'text/plain');
    $unsupportedAttempt = app(ProtectedOcrAttemptService::class)->reserve($unsupportedProof);
    protectedOcrPreparerExpectConversionFailure(fn () => app(ProtectedOcrInputPreparer::class)->prepare(protectedOcrAttemptSubmission($this, $unsupportedProof, $unsupportedAttempt['attempt_id'])), ['unsupported_source_format']);
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $unsupportedAttempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED);
    DB::table('execution_turn_journal')->where('turn_id', $unsupportedFixture['prepared']->turn_id)->update(['status' => 'completed', 'finished_at' => now()]);

    $submittedFixture = protectedOcrAttemptFixture($this, 'ocr-preparer-submitted-message');
    $submittedAttempt = app(ProtectedOcrAttemptService::class)->reserve($submittedFixture['proof']);
    $submittedSubmission = protectedOcrAttemptSubmission($this, $submittedFixture['proof'], $submittedAttempt['attempt_id']);
    app(ProtectedOcrAttemptService::class)->prepareProviderArtifact($submittedSubmission, app(ProtectedOcrInputPreparer::class), app(ProtectedOcrProviderInput::class));
    app(ProtectedOcrAttemptService::class)->markSubmitted($submittedSubmission);
    try {
        app(ProtectedOcrInputPreparer::class)->prepare($submittedSubmission);
        $this->fail('Preparation after submission was allowed');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
    }
    try {
        app(ProtectedOcrInputPreparer::class)->prepare([...$submittedSubmission, 'workspace_id' => 'wsp_00000000000000000000000000']);
        $this->fail('Preparation for out-of-scope tenant was allowed');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable');
    }
});

it('rejects tampered private locator bindings before staging', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-preparer-locator-message');
    $attempt = app(ProtectedOcrAttemptService::class)->reserve($fixture['proof']);
    $submission = protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']);
    $inputId = $fixture['prepared']->id;
    $originalPrivate = (string) DB::table('chat_message_inputs')->where('id', $inputId)->value('private_files');
    $apply = function (string $field, string $value) use ($inputId, $originalPrivate, $fixture): void {
        $private = json_decode($originalPrivate, true, 64, JSON_THROW_ON_ERROR);
        foreach ($private as $index => $entry) {
            if (is_array($entry) && ($entry['attachment_id'] ?? null) === $fixture['manifest']['attachment_id']) {
                $private[$index][$field] = $value;
            }
        }
        DB::table('chat_message_inputs')->where('id', $inputId)->update(['private_files' => json_encode($private, JSON_THROW_ON_ERROR)]);
    };
    $before = protectedOcrPreparerTempCount();
    foreach ([
        ['storage_key', 'chat-message-inputs/wrong'],
        ['storage_disk', 'local'],
        ['mime_type', 'text/plain'],
    ] as [$field, $value]) {
        $apply($field, $value);
        try {
            app(ProtectedOcrInputPreparer::class)->prepare($submission);
            $this->fail('A tampered private locator was staged');
        } catch (WikiException $error) {
            expect($error->errorCode)->toBe('protected_ocr_attempt_unavailable')->and($error->status)->toBe(404);
        }
        expect(protectedOcrPreparerTempCount())->toBe($before);
    }
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['private_files' => $originalPrivate]);
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED);
    $document = app(ProtectedOcrInputPreparer::class)->prepare($submission);
    try {
        expect($document->metadata['prepared_kind'])->toBe('direct')
            ->and($document->checksum())->toBe($fixture['manifest']['sha256']);
    } finally {
        $document->remove();
    }
});

it('stages a versioned private object through a streaming S3 getObject', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-preparer-s3-message');
    $attempt = app(ProtectedOcrAttemptService::class)->reserve($fixture['proof']);
    $submission = protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']);
    $private = protectedOcrPreparerPrivateEntry($fixture['prepared']->id, $fixture['manifest']['attachment_id']);
    $originalBytes = Storage::disk($private['storage_disk'])->get($private['storage_key']);
    $row = DB::table('chat_message_inputs')->where('id', $fixture['prepared']->id)->firstOrFail();
    $privateList = json_decode((string) ($row->private_files ?? '[]'), true, 64, JSON_THROW_ON_ERROR);
    foreach ($privateList as $index => $entry) {
        if (is_array($entry) && ($entry['attachment_id'] ?? null) === $fixture['manifest']['attachment_id']) {
            $privateList[$index]['storage_version_id'] = 'ver_s3_fixture';
        }
    }
    DB::table('chat_message_inputs')->where('id', $fixture['prepared']->id)->update(['private_files' => json_encode($privateList, JSON_THROW_ON_ERROR)]);
    $client = Mockery::mock();
    $client->shouldReceive('getObject')->once()->with(['Bucket' => 'private-bucket', 'Key' => 'root/'.$private['storage_key'], 'VersionId' => 'ver_s3_fixture', '@http' => ['stream' => true]])->andReturn(new Result(['Body' => Utils::streamFor($originalBytes)]));
    $disk = Mockery::mock(AwsS3V3Adapter::class);
    $disk->shouldReceive('getConfig')->andReturn(['bucket' => 'private-bucket']);
    $disk->shouldReceive('path')->with($private['storage_key'])->andReturn('root/'.$private['storage_key']);
    $disk->shouldReceive('getClient')->andReturn($client);
    Storage::shouldReceive('disk')->with($private['storage_disk'])->andReturn($disk);
    $document = app(ProtectedOcrInputPreparer::class)->prepare($submission);
    try {
        expect($document->checksum())->toBe($fixture['manifest']['sha256'])
            ->and($document->metadata['prepared_kind'])->toBe('direct');
    } finally {
        $document->remove();
    }
    Http::assertNothingSent();
});

it('stages an unversioned private object through a streaming S3 getObject', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-preparer-s3-unversioned-message');
    $attempt = app(ProtectedOcrAttemptService::class)->reserve($fixture['proof']);
    $submission = protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']);
    $private = protectedOcrPreparerPrivateEntry($fixture['prepared']->id, $fixture['manifest']['attachment_id']);
    $originalBytes = Storage::disk($private['storage_disk'])->get($private['storage_key']);
    $row = DB::table('chat_message_inputs')->where('id', $fixture['prepared']->id)->firstOrFail();
    $privateList = json_decode((string) ($row->private_files ?? '[]'), true, 64, JSON_THROW_ON_ERROR);
    foreach ($privateList as $index => $entry) {
        if (is_array($entry) && ($entry['attachment_id'] ?? null) === $fixture['manifest']['attachment_id']) {
            $privateList[$index]['storage_version_id'] = null;
        }
    }
    DB::table('chat_message_inputs')->where('id', $fixture['prepared']->id)->update(['private_files' => json_encode($privateList, JSON_THROW_ON_ERROR)]);
    expect(protectedOcrPreparerPrivateEntry($fixture['prepared']->id, $fixture['manifest']['attachment_id'])['storage_version_id'] ?? null)->toBeNull();
    $client = Mockery::mock();
    $client->shouldReceive('getObject')->once()->with(['Bucket' => 'private-bucket', 'Key' => 'root/'.$private['storage_key'], '@http' => ['stream' => true]])->andReturn(new Result(['Body' => Utils::streamFor($originalBytes)]));
    $disk = Mockery::mock(AwsS3V3Adapter::class);
    $disk->shouldReceive('getConfig')->andReturn(['bucket' => 'private-bucket']);
    $disk->shouldReceive('path')->with($private['storage_key'])->andReturn('root/'.$private['storage_key']);
    $disk->shouldReceive('getClient')->andReturn($client);
    Storage::shouldReceive('disk')->with($private['storage_disk'])->andReturn($disk);
    $before = protectedOcrPreparerTempCount();
    $document = app(ProtectedOcrInputPreparer::class)->prepare($submission);
    try {
        expect($document->checksum())->toBe($fixture['manifest']['sha256'])
            ->and(file_get_contents($document->path, false, null, 0, 5))->toBe('%PDF-')
            ->and($document->metadata['attempt_id'])->toBe($attempt['attempt_id'])
            ->and($document->metadata['input_id'])->toBe($fixture['prepared']->id)
            ->and($document->metadata['attachment_id'])->toBe($fixture['manifest']['attachment_id'])
            ->and($document->metadata['original_sha256'])->toBe($fixture['manifest']['sha256'])
            ->and($document->metadata['prepared_sha256'])->toBe($fixture['manifest']['sha256'])
            ->and($document->metadata['prepared_bytes'])->toBe((int) $fixture['manifest']['bytes'])
            ->and($document->metadata['provider_format'])->toBe('pdf')
            ->and($document->metadata['provider_mime_type'])->toBe('application/pdf')
            ->and($document->metadata['format'])->toBe('pdf')
            ->and($document->metadata['mime_type'])->toBe('application/pdf')
            ->and($document->metadata['pages'])->toBe(1)
            ->and($document->metadata['expected_pages'])->toBe(1)
            ->and($document->metadata['prepared_kind'])->toBe('direct')
            ->and($document->metadata)->not->toHaveKeys(['url', 'temporary_url', 'data_base64'])
            ->and(json_encode($document->metadata, JSON_THROW_ON_ERROR))->not->toContain('Synthetic OCR source');
        expect(protectedOcrPreparerTempCount())->toBe($before + 1);
        Http::assertNothingSent();
    } finally {
        $document->remove();
    }
    expect(protectedOcrPreparerTempCount())->toBe($before);
});

it('fails an unversioned private object when S3 streaming fails without leaving temps', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-preparer-s3-unversioned-failure-message');
    $attempt = app(ProtectedOcrAttemptService::class)->reserve($fixture['proof']);
    $submission = protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']);
    $private = protectedOcrPreparerPrivateEntry($fixture['prepared']->id, $fixture['manifest']['attachment_id']);
    $row = DB::table('chat_message_inputs')->where('id', $fixture['prepared']->id)->firstOrFail();
    $privateList = json_decode((string) ($row->private_files ?? '[]'), true, 64, JSON_THROW_ON_ERROR);
    foreach ($privateList as $index => $entry) {
        if (is_array($entry) && ($entry['attachment_id'] ?? null) === $fixture['manifest']['attachment_id']) {
            $privateList[$index]['storage_version_id'] = null;
        }
    }
    DB::table('chat_message_inputs')->where('id', $fixture['prepared']->id)->update(['private_files' => json_encode($privateList, JSON_THROW_ON_ERROR)]);
    expect(protectedOcrPreparerPrivateEntry($fixture['prepared']->id, $fixture['manifest']['attachment_id'])['storage_version_id'] ?? null)->toBeNull();
    $client = Mockery::mock();
    $client->shouldReceive('getObject')->once()->with(['Bucket' => 'private-bucket', 'Key' => 'root/'.$private['storage_key'], '@http' => ['stream' => true]])->andThrow(new RuntimeException('synthetic S3 failure'));
    $disk = Mockery::mock(AwsS3V3Adapter::class);
    $disk->shouldReceive('getConfig')->andReturn(['bucket' => 'private-bucket']);
    $disk->shouldReceive('path')->with($private['storage_key'])->andReturn('root/'.$private['storage_key']);
    $disk->shouldReceive('getClient')->andReturn($client);
    Storage::shouldReceive('disk')->with($private['storage_disk'])->andReturn($disk);
    $before = protectedOcrPreparerTempCount();
    protectedOcrPreparerExpectConversionFailure(fn () => app(ProtectedOcrInputPreparer::class)->prepare($submission), ['original_storage_unavailable']);
    expect(protectedOcrPreparerTempCount())->toBe($before);
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED);
    Http::assertNothingSent();
});

function protectedOcrWorkerQueue(array $fixture): string
{
    config(['chat_attachments.protected_ocr_enabled' => true]);
    Storage::disk('attachment-test')->buildTemporaryUrlsUsing(fn (string $key): string => 'https://storage.example.test/'.$key.'?X-Amz-Signature=synthetic');
    $proof = $fixture['proof'];
    $pending = app(ProtectedOcrWork::class)->poll($proof);
    expect($pending)->toBe([
        'status' => 'pending',
        'input_id' => $proof['input_id'],
        'attachment_id' => $proof['attachment_id'],
        'revision' => $proof['revision'],
        'sha256' => $proof['original_sha256'],
        'bytes' => $proof['original_bytes'],
        'turn_id' => $proof['turn_id'],
    ])->and(app(ProtectedOcrWork::class)->poll($proof))->toBe($pending);
    $attemptId = DB::table('chat_protected_ocr_attempts')->where('input_id', $proof['input_id'])->value('id');
    $queued = DB::table('jobs')->where('payload', 'like', '%RunProtectedOcr%')->sole();
    expect($queued->payload)->toContain($attemptId)->not->toContain($proof['claim_token'])->not->toContain($proof['original_sha256'])->not->toContain('Synthetic OCR source');

    return $attemptId;
}

it('runs an ids-only database job and returns only valid text to a current claim without replaying OCR', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'worker-ready');
    $attemptId = protectedOcrWorkerQueue($fixture);
    $expectedReceipt = protectedOcrAttemptReceipt();
    Http::fake(['https://api.mistral.ai/v1/ocr' => function ($request) use ($fixture, $expectedReceipt, $attemptId) {
        $artifact = DB::table('chat_protected_ocr_provider_objects')->where('attempt_id', $attemptId)->firstOrFail();
        expect($request['document'])->toBe(['type' => 'document_url', 'document_url' => 'https://storage.example.test/'.$artifact->storage_key.'?X-Amz-Signature=synthetic'])
            ->and($request['include_image_base64'])->toBeFalse()
            ->and(hash('sha256', Storage::disk($artifact->storage_disk)->get($artifact->storage_key)))->toBe($fixture['proof']['original_sha256'])
            ->and(BillingReservation::query()->sole()->max_amount)->toBe('0.000000000000');
        config(['wiki_conversion.mistral.tariff.unit_price' => '50']);

        return Http::response($expectedReceipt['response'], 200, ['x-request-id' => $expectedReceipt['request_id']]);
    }]);
    expect(Queue::connection('database')->pop())->toBeNull();
    $job = Queue::connection('protected-ocr')->pop();
    expect($job->resolveName())->toBe(RunProtectedOcr::class)
        ->and(config('queue.connections.protected-ocr.retry_after'))->toBeGreaterThan($job->timeout());
    expect(Queue::connection('protected-ocr')->pop())->toBeNull();
    $job->fire();
    $job->delete();
    app(ProtectedOcrWork::class)->run($attemptId);
    $ready = app(ProtectedOcrWork::class)->poll($fixture['proof']);
    expect($ready['status'])->toBe('ready')->and($ready['text'])->toBe($expectedReceipt['response']['pages'][0]['markdown']);
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->value('receipt_sealed'))->not->toContain($ready['text']);
    expect(BillingReservation::query()->sole()->settled_amount)->toBe('0.004000000000');
    Http::assertSentCount(1);
    $journal = DB::table('execution_turn_journal')->where('turn_id', $fixture['proof']['turn_id']);
    $journal->update(['fence' => $fixture['proof']['fence'] + 1, 'claim_token' => 'reclaimed-worker-claim']);
    expect(fn () => app(ProtectedOcrWork::class)->poll($fixture['proof']))->toThrow(WikiException::class, 'protected ocr attempt unavailable');
    expect(app(ProtectedOcrWork::class)->poll([...$fixture['proof'], 'fence' => $fixture['proof']['fence'] + 1, 'claim_token' => 'reclaimed-worker-claim']))->toBe($ready);
});

it('runs the queued protected OCR and serves validated text without a charge when billing is disabled at submission', function (bool $enableBillingBeforeReceipt): void {
    config(['billing.enabled' => false, 'wiki_conversion.mistral.tariff' => null]);
    $fixture = protectedOcrAttemptFixture($this, 'worker-ready-no-billing');
    $attemptId = protectedOcrWorkerQueue($fixture);
    $expectedReceipt = protectedOcrAttemptReceipt();
    Http::fake(['https://api.mistral.ai/v1/ocr' => function ($request) use ($fixture, $expectedReceipt, $attemptId, $enableBillingBeforeReceipt) {
        $attempt = DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->firstOrFail();
        $artifact = DB::table('chat_protected_ocr_provider_objects')->where('attempt_id', $attemptId)->firstOrFail();
        expect($attempt->status)->toBe(ProtectedOcrAttemptService::STATUS_SUBMITTED)
            ->and($attempt->billing_required)->toBeFalse()
            ->and($request['include_image_base64'])->toBeFalse()
            ->and(hash('sha256', Storage::disk($artifact->storage_disk)->get($artifact->storage_key)))->toBe($fixture['proof']['original_sha256']);
        config(['billing.enabled' => $enableBillingBeforeReceipt]);

        return Http::response($expectedReceipt['response'], 200, ['x-request-id' => $expectedReceipt['request_id']]);
    }]);

    $job = Queue::connection('protected-ocr')->pop();
    expect($job->resolveName())->toBe(RunProtectedOcr::class);
    $job->fire();
    $job->delete();
    app(ProtectedOcrWork::class)->run($attemptId);
    $ready = app(ProtectedOcrWork::class)->poll($fixture['proof']);
    expect($ready['status'])->toBe('ready')
        ->and($ready['text'])->toBe($expectedReceipt['response']['pages'][0]['markdown'])
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->value('receipt_sealed'))->not->toContain($ready['text']);
    expect(DB::table('billing_transactions')->where('kind', 'consumption')->count())->toBe(0);
    expect(AiInvocation::query()->where('attempt_id', $attemptId)->count())->toBe(0);
    $this->assertDatabaseCount('billing_reservations', 0);
    Http::assertSentCount(1);

    DB::table('execution_turn_journal')->where('turn_id', $fixture['proof']['turn_id'])->update(['lease_expires_at' => now()->subMinute()]);
    expect(fn () => app(ProtectedOcrWork::class)->poll($fixture['proof']))->toThrow(WikiException::class, 'protected ocr attempt unavailable');
})->with(['billing stays disabled' => false, 'billing enabled after submission' => true]);

it('settles reported usage even when the response cannot produce complete text', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'worker-invalid-projection');
    $attemptId = protectedOcrWorkerQueue($fixture);
    $response = protectedOcrAttemptReceipt()['response'];
    $response['usage_info']['pages_processed'] = 2;
    Http::fake(['https://api.mistral.ai/v1/ocr' => Http::response($response)]);
    app(ProtectedOcrWork::class)->run($attemptId);
    app(ProtectedOcrWork::class)->run($attemptId);
    $result = app(ProtectedOcrWork::class)->poll($fixture['proof']);
    expect($result['status'])->toBe('failed')->and($result)->not->toHaveKey('text');
    $reservation = BillingReservation::query()->sole();
    expect($reservation->settled_amount)->toBe('0.008000000000')
        ->and(DB::table('billing_transactions')->where('reservation_id', $reservation->id)->where('kind', 'consumption')->count())->toBe(1);
    Http::assertSentCount(1);
});

it('keeps post-grant failures unresolved without retries', function (int $status): void {
    $fixture = protectedOcrAttemptFixture($this, 'worker-provider-error');
    $attemptId = protectedOcrWorkerQueue($fixture);
    Http::fake(['https://api.mistral.ai/v1/ocr' => Http::response([], $status)]);
    app(ProtectedOcrWork::class)->run($attemptId);
    app(ProtectedOcrWork::class)->run($attemptId);
    $result = app(ProtectedOcrWork::class)->poll($fixture['proof']);
    $reservation = BillingReservation::query()->sole();
    expect($result['status'])->toBe('failed')->and($result)->not->toHaveKey('text')
        ->and($reservation->status)->toBe(BillingReservation::STATUS_UNKNOWN)
        ->and($reservation->max_amount)->toBe('0.000000000000')
        ->and($reservation->settled_amount)->toBeNull()
        ->and(DB::table('billing_transactions')->where('reservation_id', $reservation->id)->count())->toBe(0);
    Http::assertSentCount(1);
})->with([402, 503]);

it('never tries OCR again after a crash following the grant and cleans the object even after input deletion', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'worker-post-grant-crash', true);
    $attemptId = protectedOcrWorkerQueue($fixture);
    app(ProtectedOcrAttemptService::class)->markSubmitted(protectedOcrAttemptSubmission($this, $fixture['proof'], $attemptId));
    app(ProtectedOcrWork::class)->run($attemptId);
    expect(BillingReservation::query()->sole()->status)->toBe(BillingReservation::STATUS_HELD);
    DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->update(['submitted_at' => now()->subMinutes(7)]);
    app(ProtectedOcrWork::class)->run($attemptId);
    expect(app(ProtectedOcrWork::class)->poll($fixture['proof']))->toHaveKey('status', 'failed')->not->toHaveKey('text');
    expect(BillingReservation::query()->sole()->status)->toBe(BillingReservation::STATUS_UNKNOWN)
        ->and(AiInvocation::query()->where('attempt_id', $attemptId)->value('status'))->toBe('outcome_unknown');
    DB::table('chat_message_inputs')->where('id', $fixture['proof']['input_id'])->delete();
    $tracking = DB::table('chat_protected_ocr_provider_objects')->where('attempt_id', $attemptId);
    $artifact = $tracking->firstOrFail();
    Storage::disk($artifact->storage_disk)->assertExists($artifact->storage_key);
    $tracking->update(['expires_at' => now()->subMinute()]);
    (new CleanupProtectedOcr($attemptId))->handle(app(ProtectedOcrWork::class));
    Storage::disk($artifact->storage_disk)->assertMissing($artifact->storage_key);
    expect($tracking->exists())->toBeFalse()->and(BillingReservation::query()->sole()->status)->toBe(BillingReservation::STATUS_UNKNOWN);
    Http::assertNothingSent();
});

it('reconciles an already unknown invocation on poll without downgrading known settlement', function (bool $settled): void {
    $fixture = protectedOcrAttemptFixture($this, 'worker-recover-unknown', true);
    $attemptId = protectedOcrWorkerQueue($fixture);
    app(ProtectedOcrAttemptService::class)->markSubmitted(protectedOcrAttemptSubmission($this, $fixture['proof'], $attemptId));
    if ($settled) {
        expect(app(ProtectedOcrBillingAdmission::class)->recordOutcome($attemptId, 2))->toBeTrue();
    }
    $invocation = AiInvocation::query()->where('attempt_id', $attemptId)->sole();
    $invocation->update(['status' => 'outcome_unknown']);

    expect(app(ProtectedOcrWork::class)->poll($fixture['proof']))->toHaveKey('status', 'failed')->not->toHaveKey('text');
    app(ProtectedOcrWork::class)->run($attemptId);
    $reservation = BillingReservation::query()->sole();
    expect($reservation->status)->toBe($settled ? BillingReservation::STATUS_SETTLED : BillingReservation::STATUS_UNKNOWN)
        ->and($reservation->max_amount)->toBe('0.000000000000')
        ->and($reservation->settled_amount)->toBe($settled ? '0.008000000000' : null)
        ->and($invocation->fresh()->status)->toBe($settled ? 'completed' : 'outcome_unknown')
        ->and(DB::table('billing_transactions')->where('reservation_id', $reservation->id)->count())->toBe((int) $settled);
    Http::assertNothingSent();
})->with([false, true]);

it('fails closed without settled page usage', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'worker-no-pages');
    $attemptId = protectedOcrWorkerQueue($fixture);
    $response = protectedOcrAttemptReceipt()['response'];
    unset($response['usage_info']);
    Http::fake(['https://api.mistral.ai/v1/ocr' => Http::response($response)]);

    app(ProtectedOcrWork::class)->run($attemptId);

    expect(app(ProtectedOcrWork::class)->poll($fixture['proof']))->toHaveKey('status', 'failed')->not->toHaveKey('text');
    expect(BillingReservation::query()->sole()->status)->toBe(BillingReservation::STATUS_UNKNOWN);
    Http::assertSentCount(1);
});

it('does not open a completed receipt when durable settlement is missing', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'worker-unsettled-receipt', true);
    $attemptId = protectedOcrWorkerQueue($fixture);
    $service = app(ProtectedOcrAttemptService::class);
    $service->markSubmitted(protectedOcrAttemptSubmission($this, $fixture['proof'], $attemptId));
    $service->storeReceipt(protectedOcrAttemptScope($this, $attemptId), protectedOcrAttemptReceipt());

    config(['billing.enabled' => false]);
    expect(app(ProtectedOcrWork::class)->poll($fixture['proof']))->toHaveKey('status', 'failed')->not->toHaveKey('text');
    Http::assertNothingSent();
});

it('uses fixed retry exceptions at both OCR job boundaries', function (string $jobClass, string $table, string $code): void {
    $job = new $jobClass('synthetic-attempt');
    $retry = 0;
    DB::connection()->beforeExecuting(function (string $sql) use ($table, &$retry): void {
        if (str_contains($sql, '"'.$table.'"') && $retry++ === 0) {
            throw new QueryException('pgsql', $sql, ['synthetic-binding'], new RuntimeException('synthetic db error'));
        }
    });

    try {
        $job->handle(app(ProtectedOcrWork::class));
        $this->fail('The failed job should be retried');
    } catch (RuntimeException $exception) {
        expect($exception->getMessage())->toBe($code)
            ->and($exception->getPrevious())->toBeNull()
            ->and((string) $exception)->not->toContain('synthetic-binding', 'synthetic db error');
    }
    $job->handle(app(ProtectedOcrWork::class));
    expect($retry)->toBeGreaterThan(1);
})->with([
    [RunProtectedOcr::class, 'chat_protected_ocr_attempts', 'protected_ocr_worker_retry'],
    [CleanupProtectedOcr::class, 'chat_protected_ocr_provider_objects', 'protected_ocr_cleanup_retry'],
]);

it('tracks parent cleanup until version removal is confirmed after accepted input deletion', function (string $parent): void {
    $fixture = protectedOcrAttemptFixture($this, 'parent-cleanup', true);
    $attempt = DB::table('chat_protected_ocr_attempts')->where('input_id', $fixture['prepared']->id)->sole();
    $record = DB::table('chat_protected_ocr_provider_objects')->where('attempt_id', $attempt->id);
    $object = $record->sole();
    $scope = protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt->id);
    $accepted = $fixture['prepared']->id;
    DB::table('chat_message_inputs')->where('id', $accepted)->delete();
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $attempt->id)->exists())->toBeFalse();

    if (in_array($parent, ['project', 'company'], true)) {
        config(['envai.media.synthetic_writer_epoch' => true]);
        DB::table('media_writer_epochs')->insert(['project_id' => $this->project->getKey(), 'covered_from_birth' => true]);
    }

    $cut = app(ContentCutService::class);
    $actor = User::factory()->superAdmin()->create();
    $intents = match ($parent) {
        'chat' => $cut->deleteChat($this->project->id, $this->workspace->id, $this->chat->id),
        'workspace' => $cut->deleteWorkspace($this->project->id, $this->workspace->id),
        'project' => $cut->deleteProject($actor, $this->project->id),
        'company' => $cut->deleteCompany($actor, $this->tenant['company']->id),
    };
    Storage::disk($object->storage_disk)->delete($object->storage_key);
    $record->update(['storage_disk' => 'ocr-version-test']);
    config(['filesystems.disks.ocr-version-test.bucket' => 'test-bucket']);
    $client = Mockery::mock();
    $disk = Mockery::mock(AwsS3V3Adapter::class);
    $disk->shouldReceive('getClient')->andReturn($client);
    Storage::set('ocr-version-test', $disk);
    $list = ['Bucket' => 'test-bucket', 'Prefix' => $object->storage_key, 'MaxKeys' => 1000];
    $client->shouldReceive('listObjectVersions')->once()->with($list)->andThrow(new RuntimeException('synthetic cleanup error'));
    $client->shouldReceive('listObjectVersions')->twice()->with($list)->andReturn([
        'Versions' => [['Key' => $object->storage_key, 'VersionId' => 'version-one'], ['Key' => $object->storage_key, 'VersionId' => 'version-two']],
        'DeleteMarkers' => [['Key' => $object->storage_key, 'VersionId' => 'marker']],
    ], []);
    foreach (['version-one', 'version-two', 'marker'] as $version) {
        $client->shouldReceive('deleteObject')->once()->with(['Bucket' => 'test-bucket', 'Key' => $object->storage_key, 'VersionId' => $version]);
    }
    Storage::fake('s3');
    config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);
    new FakeFilesystemHttpFake(directories: ['/workspaces/'.$this->workspace->id]);
    $cleanup = app(ContentCleanupService::class);
    $leaf = $intents[0];
    expect($cleanup->process($leaf->id))->toBeFalse()
        ->and($leaf->fresh()->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
        ->and($leaf->fresh()->last_error_code)->toBe('protected_ocr_prepared_artifact_cleanup_pending')
        ->and($record->exists())->toBeTrue();
    expect(fn () => app(ProtectedOcrAttemptService::class)->prepareProviderArtifact($scope, app(ProtectedOcrInputPreparer::class), app(ProtectedOcrProviderInput::class)))
        ->toThrow(WikiException::class, 'protected ocr attempt unavailable');
    foreach (array_slice($intents, 1) as $intent) {
        expect($cleanup->process($intent->id))->toBeFalse();
    }
    DB::table('execution_turn_journal')->where('turn_id', $fixture['proof']['turn_id'])->update(['status' => 'completed']);
    foreach ($intents as $intent) {
        $completed = $cleanup->process($intent->id);
        $this->assertTrue($completed, (string) $intent->fresh()->last_error_code);
    }
    expect($record->exists())->toBeFalse();
    Http::assertNotSent(fn ($request) => $request->url() === 'https://api.mistral.ai/v1/ocr');
})->with(['chat', 'workspace', 'project', 'company']);

it('does not publish prepared bytes if the chat is cut after provider cleanup is registered', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'parent-cut-before-store');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($fixture['proof']);
    $submission = protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt['attempt_id']);
    DB::connection()->beforeExecuting(function (string $sql): void {
        if (str_starts_with($sql, 'insert into "chat_protected_ocr_provider_objects"')) {
            DB::afterCommit(fn () => app(ContentCutService::class)->deleteChat($this->project->id, $this->workspace->id, $this->chat->id));
        }
    });

    expect(fn () => $service->prepareProviderArtifact($submission, app(ProtectedOcrInputPreparer::class), app(ProtectedOcrProviderInput::class)))
        ->toThrow(WikiException::class, 'protected ocr attempt unavailable');
    $record = DB::table('chat_protected_ocr_provider_objects')->where('attempt_id', $attempt['attempt_id'])->sole();
    Storage::disk($record->storage_disk)->assertMissing($record->storage_key);
    expect($this->chat->fresh()->trashed())->toBeTrue();
    Http::assertNothingSent();
});

it('does not send if the queued turn loses authorization or if the private bytes are different', function (bool $lostClaim): void {
    $fixture = protectedOcrAttemptFixture($this, 'worker-pre-grant-denial');
    $attemptId = protectedOcrWorkerQueue($fixture);
    if ($lostClaim) {
        DB::table('execution_turn_journal')->where('turn_id', $fixture['proof']['turn_id'])->update(['lease_expires_at' => now()->subMinute()]);
    } else {
        $entry = protectedOcrPreparerPrivateEntry($fixture['proof']['input_id'], $fixture['proof']['attachment_id']);
        Storage::disk($entry['storage_disk'])->put($entry['storage_key'], str_repeat('x', $fixture['proof']['original_bytes']));
    }
    app(ProtectedOcrWork::class)->run($attemptId);
    expect(BillingReservation::query()->count())->toBe(0)
        ->and(DB::table('chat_protected_ocr_provider_objects')->count())->toBe(0)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->value('status'))->toBe($lostClaim ? 'reserved' : 'failed');
    Http::assertNothingSent();
})->with([true, false]);

it('submits only the rendered PDF for DOCX and spreadsheets', function (string $format): void {
    [$sourceBytes, $mime] = match ($format) {
        'docx' => [protectedOcrPreparerDocxBytes(), 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'],
        'xlsx' => [protectedOcrPreparerXlsxBytes(), 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'],
        'csv' => ["Column A,Column B\nSynthetic value,Another value\n", 'text/csv'],
    };
    $fixture = protectedOcrAttemptFixture($this, 'worker-provider-format-'.$format);
    $fixture['proof'] = protectedOcrPreparerMutateToFormat($fixture, $sourceBytes, $format, $mime);
    $attemptId = protectedOcrWorkerQueue($fixture);
    Http::fake(['https://api.mistral.ai/v1/ocr' => function () use ($format, $sourceBytes, $attemptId) {
        $artifact = DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->firstOrFail();
        $contents = Storage::disk('attachment-test')->get($artifact->prepared_storage_key);
        expect(hash('sha256', $contents))->toBe($artifact->prepared_sha256);
        if ($format === 'docx') {
            expect($contents)->toStartWith('%PDF-')->not->toBe($sourceBytes)->and($artifact->prepared_kind)->toBe('docx_pdf')->and($artifact->prepared_source_format)->toBe('docx')->and((int) $artifact->prepared_pages)->toBeGreaterThanOrEqual(1)->and($artifact->prepared_sha256)->not->toBe(hash('sha256', $sourceBytes));
        } else {
            expect($contents)->toStartWith('%PDF-')->not->toBe($sourceBytes)->and($artifact->prepared_kind)->toBe('spreadsheet_pdf');
        }
        $count = $artifact->prepared_pages ?? 1;

        return Http::response(['pages' => array_map(fn (int $index): array => ['index' => $index, 'markdown' => 'Synthetic result page '.$index], range(0, $count - 1)), 'usage_info' => ['pages_processed' => $count]]);
    }]);
    app(ProtectedOcrWork::class)->run($attemptId);
    app(ProtectedOcrWork::class)->run($attemptId);
    $ready = app(ProtectedOcrWork::class)->poll($fixture['proof']);
    expect($ready['status'])->toBe('ready');
    expect(app(ProtectedOcrWork::class)->poll($fixture['proof']))->toBe($ready);
    $private = protectedOcrPreparerPrivateEntry($fixture['proof']['input_id'], $fixture['proof']['attachment_id']);
    expect(Storage::disk($private['storage_disk'])->get($private['storage_key']))->toBe($sourceBytes);
    expect(BillingReservation::query()->sole()->status)->toBe(BillingReservation::STATUS_SETTLED);
    Http::assertSentCount(1);
})->with(['docx', 'xlsx', 'csv']);

it('fails DOCX preparation without temps or provider calls when the rendered PDF is unusable', function (): void {
    config(['chat_attachments.docx_pdf_url' => protectedOcrDocxStubUrl('blank')]);
    $fixture = protectedOcrAttemptFixture($this, 'ocr-preparer-docx-unusable-message');
    $bytes = protectedOcrPreparerDocxBytes();
    $proof = protectedOcrPreparerMutateToFormat($fixture, $bytes, 'docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document');
    $attempt = app(ProtectedOcrAttemptService::class)->reserve($proof);
    $before = protectedOcrPreparerTempCount();
    try {
        app(ProtectedOcrInputPreparer::class)->prepare(protectedOcrAttemptSubmission($this, $proof, $attempt['attempt_id']));
        $this->fail('An unusable rendered PDF was prepared');
    } catch (ConversionException) {
    }
    expect(protectedOcrPreparerTempCount())->toBe($before)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('prepared_kind'))->toBeNull();
    Http::assertNothingSent();
});

it('prepares an image-bearing rendered DOCX PDF for OCR without any text requirement', function (): void {
    config(['chat_attachments.docx_pdf_url' => protectedOcrDocxStubUrl('image')]);
    $fixture = protectedOcrAttemptFixture($this, 'ocr-preparer-docx-image-message');
    $bytes = protectedOcrPreparerDocxBytes();
    $proof = protectedOcrPreparerMutateToFormat($fixture, $bytes, 'docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document');
    $attempt = app(ProtectedOcrAttemptService::class)->reserve($proof);
    $submission = protectedOcrAttemptSubmission($this, $proof, $attempt['attempt_id']);
    $document = app(ProtectedOcrInputPreparer::class)->prepare($submission);
    try {
        $rendered = file_get_contents($document->path);
        expect($rendered)->toStartWith('%PDF-')
            ->and($rendered)->toContain('/Subtype /Image')
            ->and($rendered)->not->toBe($bytes)
            ->and($document->metadata['prepared_kind'])->toBe('docx_pdf')
            ->and($document->metadata['source_format'])->toBe('docx')
            ->and($document->metadata['pages'])->toBe(1)
            ->and($document->metadata['prepared_sha256'])->toBe(hash('sha256', $rendered))
            ->and($document->metadata['prepared_sha256'])->not->toBe(hash('sha256', $bytes))
            ->and($document->metadata['original_sha256'])->toBe(hash('sha256', $bytes));
    } finally {
        $document->remove();
    }
    $stored = app(ProtectedOcrAttemptService::class)->prepareProviderArtifact($submission, app(ProtectedOcrInputPreparer::class), app(ProtectedOcrProviderInput::class));
    $row = DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->firstOrFail();
    $providerBytes = Storage::disk($stored['storage_disk'])->get($row->prepared_storage_key);
    expect($providerBytes)->toStartWith('%PDF-')->toContain('/Subtype /Image')->not->toBe($bytes)
        ->and($row->prepared_sha256)->toBe(hash('sha256', $providerBytes));
    $private = protectedOcrPreparerPrivateEntry($fixture['prepared']->id, $fixture['manifest']['attachment_id']);
    expect(Storage::disk($private['storage_disk'])->get($private['storage_key']))->toBe($bytes);
    Http::assertNothingSent();
});

it('submits only the image-bearing rendered PDF for a DOCX with a photo page', function (): void {
    config(['chat_attachments.docx_pdf_url' => protectedOcrDocxStubUrl('image')]);
    $fixture = protectedOcrAttemptFixture($this, 'worker-docx-image-message');
    $bytes = protectedOcrPreparerDocxBytes();
    $fixture['proof'] = protectedOcrPreparerMutateToFormat($fixture, $bytes, 'docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document');
    $attemptId = protectedOcrWorkerQueue($fixture);
    Http::fake(['https://api.mistral.ai/v1/ocr' => function () use ($bytes, $attemptId) {
        $artifact = DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->firstOrFail();
        $contents = Storage::disk('attachment-test')->get($artifact->prepared_storage_key);
        expect($contents)->toStartWith('%PDF-')->toContain('/Subtype /Image')->not->toBe($bytes)
            ->and($artifact->prepared_kind)->toBe('docx_pdf')
            ->and($artifact->prepared_sha256)->toBe(hash('sha256', $contents))
            ->and($artifact->prepared_sha256)->not->toBe(hash('sha256', $bytes));

        return Http::response(['pages' => [['index' => 0, 'markdown' => 'Text read from the photo page']], 'usage_info' => ['pages_processed' => 1]]);
    }]);
    app(ProtectedOcrWork::class)->run($attemptId);
    $ready = app(ProtectedOcrWork::class)->poll($fixture['proof']);
    expect($ready['status'])->toBe('ready')->and($ready['text'])->toBe('Text read from the photo page');
    $private = protectedOcrPreparerPrivateEntry($fixture['proof']['input_id'], $fixture['proof']['attachment_id']);
    expect(Storage::disk($private['storage_disk'])->get($private['storage_key']))->toBe($bytes);
    expect(BillingReservation::query()->sole()->status)->toBe(BillingReservation::STATUS_SETTLED);
    Http::assertSentCount(1);
});

it('fails DOCX admission closed without any provider submission for unusable rendered PDFs', function (string $mode): void {
    config(['chat_attachments.docx_pdf_url' => protectedOcrDocxStubUrl($mode)]);
    $fixture = protectedOcrAttemptFixture($this, 'worker-docx-unusable-'.$mode);
    $bytes = protectedOcrPreparerDocxBytes();
    $fixture['proof'] = protectedOcrPreparerMutateToFormat($fixture, $bytes, 'docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document');
    $attemptId = protectedOcrWorkerQueue($fixture);
    $before = protectedOcrPreparerTempCount();
    app(ProtectedOcrWork::class)->run($attemptId);
    app(ProtectedOcrWork::class)->run($attemptId);
    expect(app(ProtectedOcrWork::class)->poll($fixture['proof']))->toHaveKey('status', 'failed')->not->toHaveKey('text')
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_FAILED)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->value('prepared_kind'))->toBeNull()
        ->and(DB::table('chat_protected_ocr_provider_objects')->where('attempt_id', $attemptId)->exists())->toBeFalse()
        ->and(BillingReservation::query()->count())->toBe(0)
        ->and(AiInvocation::query()->count())->toBe(0)
        ->and(protectedOcrPreparerTempCount())->toBe($before);
    Http::assertNothingSent();
})->with(['malformed', 'encrypted', 'truncated']);

it('rejects a rendered DOCX PDF above the configured page or byte limit without billing or a provider call', function (string $limit, string $reason): void {
    $fixture = protectedOcrAttemptFixture($this, 'worker-docx-limit-'.$limit);
    $bytes = protectedOcrPreparerDocxBytes();
    $fixture['proof'] = protectedOcrPreparerMutateToFormat($fixture, $bytes, 'docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document');
    $attemptId = protectedOcrWorkerQueue($fixture);
    if ($limit === 'pages') {
        config([
            'chat_attachments.docx_pdf_url' => protectedOcrDocxStubUrl('two-pages'),
            'chat_attachments.max_protected_pages' => 1,
        ]);
    } else {
        config(['chat_attachments.max_protected_bytes' => 8]);
    }
    $before = protectedOcrPreparerTempCount();
    try {
        app(ProtectedOcrInputPreparer::class)->prepare(protectedOcrAttemptSubmission($this, $fixture['proof'], $attemptId));
        $this->fail('A rendered DOCX PDF above the configured '.$limit.' limit was prepared');
    } catch (ConversionException $error) {
        expect($error->reason)->toBe($reason);
    }
    app(ProtectedOcrWork::class)->run($attemptId);
    app(ProtectedOcrWork::class)->run($attemptId);
    expect(app(ProtectedOcrWork::class)->poll($fixture['proof']))->toHaveKey('status', 'failed')->not->toHaveKey('text')
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_FAILED)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->value('prepared_kind'))->toBeNull()
        ->and(DB::table('chat_protected_ocr_provider_objects')->where('attempt_id', $attemptId)->exists())->toBeFalse()
        ->and(BillingReservation::query()->count())->toBe(0)
        ->and(AiInvocation::query()->count())->toBe(0)
        ->and(protectedOcrPreparerTempCount())->toBe($before);
    Http::assertNothingSent();
})->with([
    'pages' => ['pages', 'invalid_or_encrypted_pdf'],
    'bytes' => ['bytes', 'pdf_preparation_incomplete'],
]);

it('reuses the verified bound DOCX PDF on retry instead of rendering again', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'ocr-preparer-docx-reuse-message');
    $bytes = protectedOcrPreparerDocxBytes();
    $proof = protectedOcrPreparerMutateToFormat($fixture, $bytes, 'docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document');
    $attempt = app(ProtectedOcrAttemptService::class)->reserve($proof);
    $submission = protectedOcrAttemptSubmission($this, $proof, $attempt['attempt_id']);
    $service = app(ProtectedOcrAttemptService::class);
    $stored = $service->prepareProviderArtifact($submission, app(ProtectedOcrInputPreparer::class), app(ProtectedOcrProviderInput::class));
    $pinned = DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->firstOrFail();
    expect($pinned->prepared_kind)->toBe('docx_pdf');
    config(['chat_attachments.docx_pdf_url' => protectedOcrDocxStubUrl('error')]);
    $reused = $service->prepareProviderArtifact($submission, app(ProtectedOcrInputPreparer::class), app(ProtectedOcrProviderInput::class));
    expect($reused['prepared_storage_key'])->toBe($stored['prepared_storage_key'])
        ->and($reused['prepared_storage_version_id'])->toBe($stored['prepared_storage_version_id'])
        ->and($reused['prepared_bytes'])->toBe($stored['prepared_bytes'])
        ->and($reused['prepared_pages'])->toBe($stored['prepared_pages'])
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('prepared_sha256'))->toBe($pinned->prepared_sha256);
    Http::assertNothingSent();
    Storage::disk($stored['storage_disk'])->delete($stored['prepared_storage_key']);
    config(['chat_attachments.docx_pdf_url' => protectedOcrDocxStubUrl('success')]);
    expect(fn () => $service->prepareProviderArtifact($submission, app(ProtectedOcrInputPreparer::class), app(ProtectedOcrProviderInput::class)))
        ->toThrow(WikiException::class, 'protected ocr prepared artifact unavailable');
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('prepared_sha256'))->toBe($pinned->prepared_sha256);
    Http::assertNothingSent();
});

it('fails DOCX preparation without temps when the renderer cannot convert the source', function (): void {
    config(['chat_attachments.docx_pdf_url' => protectedOcrDocxStubUrl('error')]);
    $fixture = protectedOcrAttemptFixture($this, 'ocr-preparer-docx-malformed-message');
    $bytes = protectedOcrPreparerDocxBytes();
    $proof = protectedOcrPreparerMutateToFormat($fixture, $bytes, 'docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document');
    $attempt = app(ProtectedOcrAttemptService::class)->reserve($proof);
    $before = protectedOcrPreparerTempCount();
    try {
        app(ProtectedOcrInputPreparer::class)->prepare(protectedOcrAttemptSubmission($this, $proof, $attempt['attempt_id']));
        $this->fail('A malformed DOCX was prepared');
    } catch (ConversionException) {
    }
    expect(protectedOcrPreparerTempCount())->toBe($before)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED);
    Http::assertNothingSent();
});

it('fails the worker without billing or a model call when DOCX conversion fails', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'worker-docx-conversion-failure');
    $bytes = protectedOcrPreparerDocxBytes();
    $fixture['proof'] = protectedOcrPreparerMutateToFormat($fixture, $bytes, 'docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document');
    $attemptId = protectedOcrWorkerQueue($fixture);
    config(['chat_attachments.docx_pdf_url' => protectedOcrDocxStubUrl('error')]);
    $before = protectedOcrPreparerTempCount();
    app(ProtectedOcrWork::class)->run($attemptId);
    app(ProtectedOcrWork::class)->run($attemptId);
    expect(app(ProtectedOcrWork::class)->poll($fixture['proof']))->toHaveKey('status', 'failed')->not->toHaveKey('text')
        ->and(BillingReservation::query()->count())->toBe(0)
        ->and(AiInvocation::query()->count())->toBe(0)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_FAILED)
        ->and(protectedOcrPreparerTempCount())->toBe($before);
    Http::assertNothingSent();
});

it('refuses a newly submitted direct DOCX artifact without billing or a provider call', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'worker-direct-docx-refusal');
    $bytes = protectedOcrPreparerDocxBytes();
    $proof = protectedOcrPreparerMutateToFormat($fixture, $bytes, 'docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document');
    $service = app(ProtectedOcrAttemptService::class);
    $attempt = $service->reserve($proof);
    $row = DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->firstOrFail();
    $sha = hash('sha256', $bytes);
    $key = 'chat-protected-ocr/'.$row->project_id.'/'.$row->workspace_id.'/'.$row->chat_id.'/'.$row->input_id.'/'.$row->attachment_id.'/'.$row->revision.'/'.$sha;
    $disk = (string) $fixture['source']->storage_disk;
    Storage::disk($disk)->put($key, $bytes);
    DB::table('chat_protected_ocr_provider_objects')->insert(['attempt_id' => $attempt['attempt_id'], 'storage_disk' => $disk, 'storage_key' => $key, 'expires_at' => now()->addMinutes(10)]);
    DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->update(['prepared_kind' => 'direct', 'prepared_source_format' => 'docx', 'prepared_sha256' => $sha, 'prepared_bytes' => strlen($bytes), 'prepared_pages' => null, 'prepared_storage_key' => $key, 'prepared_storage_version_id' => null]);
    $submission = protectedOcrAttemptSubmission($this, $proof, $attempt['attempt_id']);
    try {
        $service->markSubmitted($submission);
        $this->fail('A direct DOCX artifact was submitted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('attachment_checksum_mismatch');
    }
    expect(BillingReservation::query()->count())->toBe(0)
        ->and(AiInvocation::query()->count())->toBe(0)
        ->and(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_RESERVED);
    config(['chat_attachments.protected_ocr_enabled' => true]);
    app(ProtectedOcrWork::class)->run($attempt['attempt_id']);
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $attempt['attempt_id'])->value('status'))->toBe(ProtectedOcrAttemptService::STATUS_FAILED)
        ->and(BillingReservation::query()->count())->toBe(0)
        ->and(AiInvocation::query()->count())->toBe(0);
    Http::assertNothingSent();
});

it('reads and cleans up an already settled historical direct DOCX attempt', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'worker-historical-direct-docx', true);
    $attempt = DB::table('chat_protected_ocr_attempts')->where('input_id', $fixture['proof']['input_id'])->firstOrFail();
    $service = app(ProtectedOcrAttemptService::class);
    $service->markSubmitted(protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt->id));
    $service->storeReceipt(protectedOcrAttemptScope($this, $attempt->id), protectedOcrAttemptReceipt());
    expect(app(ProtectedOcrBillingAdmission::class)->recordOutcome($attempt->id, 1))->toBeTrue();
    DB::table('chat_protected_ocr_attempts')->where('id', $attempt->id)->update(['prepared_kind' => 'direct', 'prepared_source_format' => 'docx', 'prepared_pages' => null]);
    $ready = app(ProtectedOcrWork::class)->poll($fixture['proof']);
    expect($ready['status'])->toBe('ready')
        ->and($ready['text'])->toBe(protectedOcrAttemptReceipt()['response']['pages'][0]['markdown'])
        ->and(BillingReservation::query()->sole()->status)->toBe(BillingReservation::STATUS_SETTLED);
    $tracking = DB::table('chat_protected_ocr_provider_objects')->where('attempt_id', $attempt->id);
    $artifact = $tracking->firstOrFail();
    $tracking->update(['expires_at' => now()->subMinute()]);
    expect(app(ProtectedOcrWork::class)->cleanup($attempt->id))->toBeTrue();
    Storage::disk($artifact->storage_disk)->assertMissing($artifact->storage_key);
    expect($tracking->exists())->toBeFalse();
    Http::assertNothingSent();
});

it('does not send after the bound provider artifact is removed', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'worker-object-disappeared', true);
    $attempt = DB::table('chat_protected_ocr_attempts')->where('input_id', $fixture['proof']['input_id'])->firstOrFail();
    Storage::disk('attachment-test')->delete($attempt->prepared_storage_key);
    $service = app(ProtectedOcrAttemptService::class);
    $submission = protectedOcrAttemptSubmission($this, $fixture['proof'], $attempt->id);
    expect(fn () => $service->markSubmitted($submission))->toThrow(WikiException::class, 'protected ocr prepared artifact unavailable');
    expect(BillingReservation::query()->count())->toBe(0);
    Http::assertNothingSent();
});

it('settles a completed call after its paying key is revoked without keeping a receipt', function (): void {
    $fixture = protectedOcrAttemptFixture($this, 'worker-late-after-revocation');
    $attemptId = protectedOcrWorkerQueue($fixture);
    Http::fake(['https://api.mistral.ai/v1/ocr' => function () {
        DB::table('api_keys')->where('id', $this->key->id)->update(['revoked_at' => now()]);

        return Http::response(protectedOcrAttemptReceipt()['response']);
    }]);
    app(ProtectedOcrWork::class)->run($attemptId);
    expect(BillingReservation::query()->sole()->settled_amount)->toBe('0.004000000000');
    expect(DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->value('receipt_sealed'))->toBeNull();
    expect(fn () => app(ProtectedOcrWork::class)->poll($fixture['proof']))->toThrow(WikiException::class, 'forbidden scope');
    Http::assertSentCount(1);
});
