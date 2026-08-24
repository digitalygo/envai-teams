<?php

declare(strict_types=1);

use App\Services\Pdf\Exceptions\PdfConversionException;
use App\Services\Pdf\Exceptions\PdfConversionFailure;
use App\Services\Pdf\PandocPdfConverter;
use Symfony\Component\Process\Exception\ProcessStartFailedException;
use Symfony\Component\Process\Exception\ProcessTimedOutException;
use Symfony\Component\Process\Process;

final class PandocTestProcess extends Process
{
    public function __construct(
        public readonly array $command,
        private readonly string $mode,
        private readonly string $output,
        private readonly int $exitCode = 0,
    ) {
        parent::__construct($command);
    }

    public function run(?callable $callback = null, array $env = []): int
    {
        if ($this->mode === 'timeout') {
            throw new ProcessTimedOutException($this, ProcessTimedOutException::TYPE_GENERAL);
        }

        if ($this->mode === 'missing-binary') {
            throw new ProcessStartFailedException($this, 'command not found');
        }

        if ($this->mode === 'runtime') {
            throw new RuntimeException('boom');
        }

        foreach ($this->command as $argument) {
            if (str_starts_with($argument, '--output=')) {
                @file_put_contents(substr($argument, strlen('--output=')), $this->output);
            }
        }

        return $this->exitCode;
    }
}

/**
 * @return array{0: PandocPdfConverter, 1: Closure(): ?PandocTestProcess}
 */
function pandocConverterWith(string $mode, string $output = '', int $exitCode = 0): array
{
    $process = null;

    $converter = new PandocPdfConverter(function (array $command) use (&$process, $mode, $output, $exitCode): Process {
        return $process = new PandocTestProcess($command, $mode, $output, $exitCode);
    });

    return [$converter, function () use (&$process): ?PandocTestProcess {
        return $process;
    }];
}

function pandocTempDir(PandocTestProcess $process): string
{
    $outputArgument = collect($process->command)->first(fn (string $argument): bool => str_starts_with($argument, '--output='));

    return dirname(substr((string) $outputArgument, strlen('--output=')));
}

function renderMarkdownWithConverterFlags(array $command, string $format, string $content, bool $expectEmptyStderr = true): string
{
    $arguments = collect($command)
        ->reject(fn (string $argument): bool => str_starts_with($argument, '--output=') || str_starts_with($argument, '--pdf-engine='))
        ->map(fn (string $argument): string => $argument === '--to=pdf' ? '--to='.$format : $argument)
        ->values()
        ->all();

    array_pop($arguments);

    $contentFile = tempnam(sys_get_temp_dir(), 'envai-render-');
    @file_put_contents($contentFile, $content);

    try {
        $process = new Process([...$arguments, $contentFile]);
        $process->run();

        expect($process->getExitCode())->toBe(0);

        if ($expectEmptyStderr) {
            expect($process->getErrorOutput())->toBe('');
        }

        return $process->getOutput();
    } finally {
        @unlink($contentFile);
    }
}

function renderHtmlWeasyPrintReceives(array $command, string $content): string
{
    return renderMarkdownWithConverterFlags($command, 'html', $content, expectEmptyStderr: false);
}

function assertHtmlHasNoFetchableReferences(string $html): void
{
    $patterns = [
        'href, src or srcset attributes' => '/href=|src=|srcset=/i',
        'css url() or @import fetches' => '/url\(|@import/i',
        'style or script markup' => '/<\/?(style|script)/i',
    ];

    foreach ($patterns as $description => $pattern) {
        preg_match_all($pattern, $html, $matches);

        $residuals = array_values(array_unique($matches[0] ?? []));

        expect($residuals)->toBe([], "Engine-facing HTML must contain no {$description}; found: ".implode(', ', $residuals));
    }
}

describe('PandocPdfConverter', function (): void {
    it('builds the pandoc invocation as an argument array', function (): void {
        [$converter, $getProcess] = pandocConverterWith('success', '%PDF-1.7 fixture');
        $converter->convert('# Hello', 'hello.md');

        $command = $getProcess()->command;

        expect($command[0])->toBe((string) config('envai.fake_filesystem.pandoc_binary', '/usr/bin/pandoc'));
        expect($command)->toContain('--sandbox');
        expect($command)->toContain('--from=commonmark_x-raw_html-raw_attribute-attributes-bracketed_spans-fenced_divs-yaml_metadata_block');
        expect($command)->toContain('--to=pdf');
        expect($command)->toContain('--pdf-engine='.(string) config('envai.fake_filesystem.pdf_engine', '/usr/bin/weasyprint'));
        expect($command)->toContain('--lua-filter='.base_path('resources/pandoc/reject-active-content.lua'));

        $tmpDir = pandocTempDir($getProcess());
        expect($tmpDir)->toStartWith(sys_get_temp_dir().'/envai-pdf-');
        expect($command[array_key_last($command)])->toBe($tmpDir.'/in.md');
    });

    it('returns the converted pdf bytes', function (): void {
        [$converter] = pandocConverterWith('success', "%PDF-1.7\nfixture");

        $pdf = $converter->convert('# Hello', 'hello.md');

        expect($pdf)->toBe("%PDF-1.7\nfixture");
    });

    it('removes the temp directory after a successful conversion', function (): void {
        [$converter, $getProcess] = pandocConverterWith('success', '%PDF-1.7 fixture');

        $converter->convert('# Hello', 'hello.md');

        $tmpDir = pandocTempDir($getProcess());
        expect(is_dir($tmpDir))->toBeFalse();
        expect(file_exists($tmpDir.'/in.md'))->toBeFalse();
    });

    it('removes the temp directory when the process fails', function (): void {
        [$converter, $getProcess] = pandocConverterWith('failure', '', 1);

        expect(fn () => $converter->convert('# Hello', 'hello.md'))
            ->toThrow(function (PdfConversionException $e): void {
                expect($e->reason())->toBe(PdfConversionFailure::ExecutionFailure);
            });

        $tmpDir = pandocTempDir($getProcess());
        expect(is_dir($tmpDir))->toBeFalse();
    });

    it('removes the temp directory when the process times out', function (): void {
        [$converter, $getProcess] = pandocConverterWith('timeout');

        expect(fn () => $converter->convert('# Hello', 'hello.md'))
            ->toThrow(function (PdfConversionException $e): void {
                expect($e->reason())->toBe(PdfConversionFailure::Timeout);
            });

        $tmpDir = pandocTempDir($getProcess());
        expect(is_dir($tmpDir))->toBeFalse();
    });

    it('rejects output that is not a pdf document', function (): void {
        [$converter] = pandocConverterWith('success', 'not-a-pdf-at-all');

        expect(fn () => $converter->convert('# Hello', 'hello.md'))
            ->toThrow(function (PdfConversionException $e): void {
                expect($e->reason())->toBe(PdfConversionFailure::InvalidOutput);
            });
    });

    it('rejects oversized pdf output', function (): void {
        config()->set('envai.fake_filesystem.limits.pdf_max_output_bytes', 32);
        [$converter] = pandocConverterWith('success', str_repeat('%PDF-1.7', 100));

        expect(fn () => $converter->convert('# Hello', 'hello.md'))
            ->toThrow(function (PdfConversionException $e): void {
                expect($e->reason())->toBe(PdfConversionFailure::OversizedOutput);
            });
    });

    it('maps a process timeout to a timeout failure', function (): void {
        [$converter] = pandocConverterWith('timeout');

        expect(fn () => $converter->convert('# Hello', 'hello.md'))
            ->toThrow(function (PdfConversionException $e): void {
                expect($e->reason())->toBe(PdfConversionFailure::Timeout);
            });
    });

    it('maps a failed process start to a missing binary failure', function (): void {
        [$converter] = pandocConverterWith('missing-binary');

        expect(fn () => $converter->convert('# Hello', 'hello.md'))
            ->toThrow(function (PdfConversionException $e): void {
                expect($e->reason())->toBe(PdfConversionFailure::MissingBinary);
            });
    });

    it('maps exit code 127 to a missing binary failure', function (): void {
        [$converter] = pandocConverterWith('failure', '', 127);

        expect(fn () => $converter->convert('# Hello', 'hello.md'))
            ->toThrow(function (PdfConversionException $e): void {
                expect($e->reason())->toBe(PdfConversionFailure::MissingBinary);
            });
    });

    it('maps a non-zero exit code to an execution failure', function (): void {
        [$converter] = pandocConverterWith('failure', '', 3);

        expect(fn () => $converter->convert('# Hello', 'hello.md'))
            ->toThrow(function (PdfConversionException $e): void {
                expect($e->reason())->toBe(PdfConversionFailure::ExecutionFailure);
            });
    });

    it('maps an unexpected process exception to an execution failure', function (): void {
        [$converter] = pandocConverterWith('runtime');

        expect(fn () => $converter->convert('# Hello', 'hello.md'))
            ->toThrow(function (PdfConversionException $e): void {
                expect($e->reason())->toBe(PdfConversionFailure::ExecutionFailure);
            });
    });

    it('converts a minimal markdown document to a real pdf when pandoc is available', function (): void {
        if (! file_exists('/usr/bin/pandoc')) {
            $this->markTestSkipped('pandoc is not installed in this environment.');
        }

        $converter = new PandocPdfConverter;
        $pdf = $converter->convert(
            "# Hello\n\nA paragraph with [a link](https://example.com) and an image:\n\n![alt](https://example.com/image.png)\n\n<script>alert('x')</script>",
            'hello.md',
        );

        expect($pdf)->toStartWith('%PDF-');
        expect(strlen($pdf))->toBeGreaterThan(100);
        expect(glob(sys_get_temp_dir().'/envai-pdf-*') ?: [])->toBeEmpty();
    });

    it('strips active content from a crafted document when pandoc is available', function (): void {
        if (! file_exists('/usr/bin/pandoc')) {
            $this->markTestSkipped('pandoc is not installed in this environment.');
        }

        $input = <<<'MD'
---
title: Crafted
header-includes: |
  <style>@import url("http://internal/evil.css");</style>
---

# Header {#id .cls style="background-image:url(http://internal/h.png)"}

[styled span]{style="background-image:url(http://internal/y.png)"}

::: {style="background-image:url(http://internal/z.png)"}
fenced div
:::

`raw html`{=html}

Paragraph with [a link](http://internal/link) and an autolink <http://internal/auto> and an image ![alt](http://internal/image.png).

<script>alert(1)</script>
MD;

        [$converter, $getProcess] = pandocConverterWith('success', '%PDF-1.7 fixture');
        $converter->convert($input, 'crafted.md');

        $command = $getProcess()->command;
        expect($command)->toContain('--from=commonmark_x-raw_html-raw_attribute-attributes-bracketed_spans-fenced_divs-yaml_metadata_block');

        $realPdf = (new PandocPdfConverter)->convert($input, 'crafted.md');
        expect($realPdf)->toStartWith('%PDF-');
        expect(strlen($realPdf))->toBeGreaterThan(100);

        $plain = renderMarkdownWithConverterFlags($command, 'plain', $input);
        expect($plain)->toContain('a link');
        expect($plain)->not->toContain('](');
        expect($plain)->not->toContain('![');
        expect($plain)->not->toContain('<script');

        $native = renderMarkdownWithConverterFlags($command, 'native', $input);
        expect($native)->not->toContain('Link');
        expect($native)->not->toContain('Image');
        expect($native)->not->toContain('RawInline');
        expect($native)->not->toContain('RawBlock');
        expect($native)->not->toContain('"style"');

        $html = renderHtmlWeasyPrintReceives($command, $input);
        assertHtmlHasNoFetchableReferences($html);
    });
});
