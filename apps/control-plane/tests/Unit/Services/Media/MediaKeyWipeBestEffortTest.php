<?php

declare(strict_types=1);

use Symfony\Component\Process\Process;

it('keeps media encryption available when sodium_memzero is unavailable', function (): void {
    $script = <<<'PHP'
<?php

require 'vendor/autoload.php';

$cipher = new App\Services\Media\MediaEncryptionService;
$key = random_bytes(32);
$envelope = $cipher->encryptString('secret', $key, 'generation-1', 'prompt');

echo $cipher->decryptString($envelope, $key, 'generation-1', 'prompt') === 'secret' ? 'WIPE-BEST-EFFORT-OK' : 'WIPE-FAILED';
PHP;

    $path = tempnam(sys_get_temp_dir(), 'envai-media-').'.php';
    file_put_contents($path, $script);

    try {
        $process = Process::fromShellCommandline(sprintf(
            '%s -d disable_functions=sodium_memzero %s',
            escapeshellarg(PHP_BINARY),
            escapeshellarg($path),
        ))
            ->setWorkingDirectory(base_path())
            ->setTimeout(30);
        $process->run();

        expect($process->getExitCode())->toBe(0);
        expect($process->getOutput())->toContain('WIPE-BEST-EFFORT-OK');
    } finally {
        @unlink($path);
    }
});
