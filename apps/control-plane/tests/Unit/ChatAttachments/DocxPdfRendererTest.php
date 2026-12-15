<?php

declare(strict_types=1);

use App\Services\ChatAttachments\DocxPdfRenderer;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\TemporaryDocument;
use Symfony\Component\Process\Process;

function docxPdfFixture(): string
{
    $path = TemporaryDocument::create();
    $zip = new ZipArchive;
    expect($zip->open($path, ZipArchive::OVERWRITE))->toBeTrue();
    $zip->addFromString('[Content_Types].xml', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>');
    $zip->addFromString('_rels/.rels', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package-relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>');
    $zip->addFromString('word/document.xml', '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t xml:space="preserve">Synthetic OCR fixture for BudgetMind.</w:t></w:r></w:p><w:p><w:r><w:t xml:space="preserve">Contact marta@example.com for details.</w:t></w:r></w:p></w:body></w:document>');
    expect($zip->close())->toBeTrue();

    return $path;
}

function docxPdfPlainZipFixture(): string
{
    $path = TemporaryDocument::create();
    $zip = new ZipArchive;
    expect($zip->open($path, ZipArchive::OVERWRITE))->toBeTrue();
    $zip->addFromString('plain.txt', 'not a word document');
    expect($zip->close())->toBeTrue();

    return $path;
}

function docxPdfStubRecordPath(): string
{
    return sys_get_temp_dir().'/docx-pdf-stub-requests.log';
}

function docxPdfStubRecordCount(): int
{
    $path = docxPdfStubRecordPath();

    return is_file($path) ? count(file($path)) : 0;
}

function docxPdfStubLastRecord(): array
{
    $lines = file(docxPdfStubRecordPath());

    return json_decode(end($lines), true, 64, JSON_THROW_ON_ERROR);
}

function docxPdfStubUrl(string $mode): string
{
    static $process = null;
    static $baseUrl = null;
    if ($baseUrl !== null) {
        return $baseUrl.'/'.$mode;
    }
    $socket = stream_socket_server('tcp://127.0.0.1:0');
    expect($socket)->not->toBeFalse();
    $name = stream_socket_get_name($socket, false);
    fclose($socket);
    $port = (int) substr((string) $name, strrpos((string) $name, ':') + 1);

    $router = TemporaryDocument::create().'.php';
    file_put_contents($router, <<<'PHP'
<?php
function stubPdf(string $pad = ''): string
{
    $stream = 'BT /F1 12 Tf 72 720 Td (Synthetic OCR fixture for BudgetMind.) Tj ET';
    $objects = [
        '1 0 obj<< /Type /Catalog /Pages 2 0 R >>endobj',
        '2 0 obj<< /Type /Pages /Kids [3 0 R] /Count 1 >>endobj',
        '3 0 obj<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>endobj',
        '4 0 obj<< /Length '.strlen($stream).' >>stream
'.$stream.'
endstreamendobj',
        '5 0 obj<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>endobj',
    ];
    $pdf = "%PDF-1.4\n";
    if ($pad !== '') {
        $pdf .= '%'.$pad."\n";
    }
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
$record = [
    'method' => $_SERVER['REQUEST_METHOD'] ?? '',
    'fields' => array_keys($_POST),
    'files' => array_map(static fn (array $file): array => [
        'name' => $file['name'] ?? null,
        'type' => $file['type'] ?? null,
        'size' => $file['size'] ?? null,
        'error' => $file['error'] ?? null,
    ], $_FILES),
];
file_put_contents((string) getenv('DOCX_PDF_STUB_RECORD'), json_encode($record)."\n", FILE_APPEND);
$path = trim((string) parse_url($_SERVER['REQUEST_URI'] ?? '', PHP_URL_PATH), '/');
$mode = explode('/', $path)[0] ?? '';
if ($mode === 'success') {
    header('Content-Type: application/pdf');
    echo stubPdf();
} elseif ($mode === 'success-chunked') {
    header('Content-Type: application/pdf');
    header('Connection: close');
    echo stubPdf();
    flush();
} elseif ($mode === 'redirect') {
    header('Location: /success/forms/libreoffice/convert', true, 302);
} elseif ($mode === 'error') {
    http_response_code(500);
    header('Content-Type: text/plain');
    echo 'conversion failed';
} elseif ($mode === 'oversize-length') {
    header('Content-Type: application/pdf');
    header('Content-Length: 999999999');
    echo stubPdf();
} elseif ($mode === 'oversize-stream') {
    header('Content-Type: application/pdf');
    header('Connection: close');
    echo stubPdf(str_repeat('x', 16384));
    flush();
} elseif ($mode === 'invalid-pdf') {
    header('Content-Type: application/pdf');
    echo 'not a pdf document';
} elseif ($mode === 'wrong-type') {
    header('Content-Type: text/plain');
    echo stubPdf();
} elseif ($mode === 'slow') {
    sleep(3);
    header('Content-Type: application/pdf');
    echo stubPdf();
} else {
    http_response_code(404);
}
PHP
    );

    $process = new Process([PHP_BINARY, '-d', 'output_buffering=0', '-S', '127.0.0.1:'.$port, $router], null, ['DOCX_PDF_STUB_RECORD' => docxPdfStubRecordPath()]);
    $process->start();
    $GLOBALS['docxPdfStubProcess'] = $process;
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

function docxPdfExpectRenderFailure(callable $callback): void
{
    try {
        $callback();
    } catch (ConversionException $error) {
        expect($error->reason)->toBe('docx_pdf_render_failed');

        return;
    }
    throw new RuntimeException('expected docx_pdf_render_failed');
}

function docxPdfTemporaryCount(): int
{
    $files = glob(sys_get_temp_dir().'/wiki-conversion-*');

    return $files === false ? 0 : count($files);
}

beforeEach(function (): void {
    config([
        'chat_attachments.docx_pdf_url' => docxPdfStubUrl('success'),
        'chat_attachments.docx_pdf_timeout_seconds' => 10,
        'chat_attachments.docx_pdf_max_input_bytes' => 5242880,
        'chat_attachments.docx_pdf_max_output_bytes' => 67108864,
    ]);
    if (is_file(docxPdfStubRecordPath())) {
        unlink(docxPdfStubRecordPath());
    }
});

it('renders a staged docx to an owned private pdf through the libreoffice endpoint', function (): void {
    $source = docxPdfFixture();
    $sourceHash = hash_file('sha256', $source);
    try {
        $document = app(DocxPdfRenderer::class)->render($source);
        try {
            expect($document->metadata)->toMatchArray([
                'converter' => 'docx_pdf_libreoffice',
                'source_format' => 'docx',
                'format' => 'pdf',
                'mime_type' => 'application/pdf',
            ])->and((new finfo(FILEINFO_MIME_TYPE))->file($document->path))->toBe('application/pdf')
                ->and(file_get_contents($document->path, false, null, 0, 5))->toBe('%PDF-')
                ->and(fileperms($document->path) & 0777)->toBe(0600)
                ->and(hash_file('sha256', $source))->toBe($sourceHash);
            $record = docxPdfStubLastRecord();
            expect($record['method'])->toBe('POST')
                ->and($record['fields'])->toBe([])
                ->and($record['files'])->toHaveKey('files')
                ->and($record['files']['files']['name'])->toBe('source.docx')
                ->and($record['files']['files']['type'])->toBe('application/vnd.openxmlformats-officedocument.wordprocessingml.document')
                ->and($record['files']['files']['error'])->toBe(0);
        } finally {
            $document->remove();
        }
        expect(is_file($source))->toBeTrue();
    } finally {
        unlink($source);
    }
});

it('renders a response without a content-length header', function (): void {
    config(['chat_attachments.docx_pdf_url' => docxPdfStubUrl('success-chunked')]);
    $source = docxPdfFixture();
    try {
        $document = app(DocxPdfRenderer::class)->render($source);
        try {
            expect((new finfo(FILEINFO_MIME_TYPE))->file($document->path))->toBe('application/pdf');
        } finally {
            $document->remove();
        }
    } finally {
        unlink($source);
    }
});

it('rejects untrusted endpoint configurations before any request', function (string $url): void {
    config(['chat_attachments.docx_pdf_url' => $url]);
    $source = docxPdfFixture();
    $hits = docxPdfStubRecordCount();
    try {
        docxPdfExpectRenderFailure(static fn () => app(DocxPdfRenderer::class)->render($source));
        expect(docxPdfStubRecordCount())->toBe($hits);
    } finally {
        unlink($source);
    }
})->with([
    [''],
    ['ftp://127.0.0.1:3000'],
    ['not a url'],
    ['//127.0.0.1:3000'],
    ['http://user:pass@127.0.0.1:3000'],
    ['http://127.0.0.1:3000?downloadFrom=http://example.invalid'],
    ['http://127.0.0.1:3000#fragment'],
    ['http://127.0.0.1:99999'],
]);

it('rejects missing, empty, non-docx and oversized staged files before any request', function (): void {
    $renderer = app(DocxPdfRenderer::class);
    $hits = docxPdfStubRecordCount();
    docxPdfExpectRenderFailure(static fn () => $renderer->render(sys_get_temp_dir().'/docx-pdf-missing-source.docx'));

    $empty = TemporaryDocument::create();
    $text = TemporaryDocument::create();
    file_put_contents($text, 'plain text');
    $zip = docxPdfPlainZipFixture();
    $source = docxPdfFixture();
    try {
        docxPdfExpectRenderFailure(static fn () => $renderer->render($empty));
        docxPdfExpectRenderFailure(static fn () => $renderer->render($text));
        docxPdfExpectRenderFailure(static fn () => $renderer->render($zip));
        config(['chat_attachments.docx_pdf_max_input_bytes' => 10]);
        docxPdfExpectRenderFailure(static fn () => $renderer->render($source));
        expect(docxPdfStubRecordCount())->toBe($hits);
    } finally {
        unlink($empty);
        unlink($text);
        unlink($zip);
        unlink($source);
    }
});

it('removes the partial output on http errors, redirects and invalid pdf responses', function (string $mode): void {
    config(['chat_attachments.docx_pdf_url' => docxPdfStubUrl($mode)]);
    $source = docxPdfFixture();
    $temporaryBefore = docxPdfTemporaryCount();
    try {
        docxPdfExpectRenderFailure(static fn () => app(DocxPdfRenderer::class)->render($source));
        expect(docxPdfTemporaryCount())->toBe($temporaryBefore);
    } finally {
        unlink($source);
    }
})->with(['error', 'redirect', 'invalid-pdf', 'wrong-type']);

it('aborts oversized responses declared by length and streamed without a usable length', function (string $mode): void {
    config([
        'chat_attachments.docx_pdf_url' => docxPdfStubUrl($mode),
        'chat_attachments.docx_pdf_max_output_bytes' => 4096,
    ]);
    $source = docxPdfFixture();
    $temporaryBefore = docxPdfTemporaryCount();
    try {
        docxPdfExpectRenderFailure(static fn () => app(DocxPdfRenderer::class)->render($source));
        expect(docxPdfTemporaryCount())->toBe($temporaryBefore);
    } finally {
        unlink($source);
    }
})->with(['oversize-length', 'oversize-stream']);

it('times out a slow renderer within the configured bound', function (): void {
    config([
        'chat_attachments.docx_pdf_url' => docxPdfStubUrl('slow'),
        'chat_attachments.docx_pdf_timeout_seconds' => 1,
    ]);
    $source = docxPdfFixture();
    try {
        $started = microtime(true);
        docxPdfExpectRenderFailure(static fn () => app(DocxPdfRenderer::class)->render($source));
        expect(microtime(true) - $started)->toBeLessThan(2.5);
    } finally {
        unlink($source);
    }
});

it('fails closed when the renderer service is unreachable', function (): void {
    config(['chat_attachments.docx_pdf_url' => 'http://127.0.0.1:1']);
    $source = docxPdfFixture();
    try {
        docxPdfExpectRenderFailure(static fn () => app(DocxPdfRenderer::class)->render($source));
    } finally {
        unlink($source);
    }
});

it('renders the real isolated libreoffice fixture when explicitly enabled', function (): void {
    $fixture = (string) env('ENVAI_DOCX_PDF_FIXTURE', '');
    $configuredUrl = (string) env('CHAT_ATTACHMENTS_DOCX_PDF_URL', '');
    if ($fixture === '' || ! is_file($fixture) || $configuredUrl === '') {
        $this->markTestSkipped('real docx pdf rendering requires ENVAI_DOCX_PDF_FIXTURE and CHAT_ATTACHMENTS_DOCX_PDF_URL');
    }
    config(['chat_attachments.docx_pdf_url' => $configuredUrl]);
    $sourceHash = hash_file('sha256', $fixture);
    $document = app(DocxPdfRenderer::class)->render($fixture);
    try {
        $pdftotext = (string) config('wiki_conversion.pdftotext', 'pdftotext');
        $process = new Process([$pdftotext, '--', $document->path, '-']);
        $process->mustRun();
        expect($document->metadata['format'])->toBe('pdf')
            ->and($document->metadata['mime_type'])->toBe('application/pdf')
            ->and((new finfo(FILEINFO_MIME_TYPE))->file($document->path))->toBe('application/pdf')
            ->and($process->getOutput())->toContain('Synthetic OCR fixture for BudgetMind.', 'marta@example.com')
            ->and(hash_file('sha256', $fixture))->toBe($sourceHash);
    } finally {
        $document->remove();
    }
});
