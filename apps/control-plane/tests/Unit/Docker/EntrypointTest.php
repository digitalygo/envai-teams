<?php

declare(strict_types=1);

use Symfony\Component\Filesystem\Filesystem;
use Symfony\Component\Process\Process;

beforeEach(function (): void {
    $this->tempDir = sys_get_temp_dir().'/envai-entrypoint-'.uniqid('', true);
    $this->stubDir = $this->tempDir.'/stubs';
    $this->workDir = $this->tempDir.'/work';

    mkdir($this->stubDir, 0700, true);
    mkdir($this->workDir, 0700, true);

    file_put_contents($this->stubDir.'/apache2-foreground', "#!/bin/sh\necho \"role=\$CONTAINER_ROLE\"\n");
    file_put_contents($this->stubDir.'/php', "#!/bin/sh\necho \"role=\$CONTAINER_ROLE args=\$*\"\n");
    chmod($this->stubDir.'/apache2-foreground', 0755);
    chmod($this->stubDir.'/php', 0755);

    $this->entrypoint = base_path('docker/production/docker-entrypoint.sh');
    $this->writableDirectories = [
        'storage/app/private',
        'storage/app/public',
        'storage/framework/cache/data',
        'storage/framework/sessions',
        'storage/framework/testing',
        'storage/framework/views',
        'storage/logs',
        'bootstrap/cache',
    ];
});

afterEach(function (): void {
    (new Filesystem)->remove($this->tempDir);
});

it('creates the Laravel writable runtime directories and exports the resolved role', function (?string $role, array $expectedFragments): void {
    $command = sprintf(
        '%s PATH=%s sh %s',
        $role === null ? 'env -u CONTAINER_ROLE' : 'env CONTAINER_ROLE='.escapeshellarg($role),
        escapeshellarg($this->stubDir.':'.(string) getenv('PATH')),
        escapeshellarg($this->entrypoint),
    );

    $process = Process::fromShellCommandline($command);
    $process->setWorkingDirectory($this->workDir);
    $process->run();

    expect($process->getExitCode())->toBe(0);

    foreach ($expectedFragments as $fragment) {
        expect($process->getOutput())->toContain($fragment);
    }

    foreach ($this->writableDirectories as $directory) {
        expect(is_dir($this->workDir.'/'.$directory))->toBeTrue();
    }
})->with([
    'default role' => [null, ['role=app']],
    'queue worker role' => ['queue-worker', ['role=queue-worker', 'queue:work']],
    'scheduler role' => ['scheduler', ['role=scheduler', 'schedule:work']],
    'migration role' => ['migrate', ['role=migrate', 'migrate --force --no-interaction']],
]);

it('rejects an unknown role without dispatching a known role', function (): void {
    $process = Process::fromShellCommandline(sprintf(
        'env CONTAINER_ROLE=unknown PATH=%s sh %s',
        escapeshellarg($this->stubDir.':'.(string) getenv('PATH')),
        escapeshellarg($this->entrypoint),
    ));
    $process->setWorkingDirectory($this->workDir);
    $process->run();

    expect($process->getExitCode())->toBe(64)
        ->and($process->getErrorOutput())->toContain('unknown CONTAINER_ROLE: unknown')
        ->and($process->getOutput())->not->toContain('role=');
});

it('fails fast and skips role dispatch when the writable directories cannot be created', function (): void {
    file_put_contents($this->workDir.'/storage', 'blocked');

    $process = Process::fromShellCommandline(sprintf(
        'env -u CONTAINER_ROLE PATH=%s sh %s',
        escapeshellarg($this->stubDir.':'.(string) getenv('PATH')),
        escapeshellarg($this->entrypoint),
    ));
    $process->setWorkingDirectory($this->workDir);
    $process->run();

    expect($process->getExitCode())->not->toBe(0)
        ->and($process->getOutput())->not->toContain('role=app');
});
