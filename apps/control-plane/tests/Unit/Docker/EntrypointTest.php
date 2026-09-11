<?php

declare(strict_types=1);

use Symfony\Component\Process\Process;

beforeEach(function (): void {
    $this->stubDir = sys_get_temp_dir().'/envai-entrypoint-'.uniqid('', true);
    mkdir($this->stubDir, 0777, true);

    file_put_contents($this->stubDir.'/apache2-foreground', "#!/bin/sh\necho \"role=\$CONTAINER_ROLE\"\n");
    file_put_contents($this->stubDir.'/php', "#!/bin/sh\necho \"role=\$CONTAINER_ROLE args=\$*\"\n");
    chmod($this->stubDir.'/apache2-foreground', 0755);
    chmod($this->stubDir.'/php', 0755);

    $this->entrypoint = base_path('docker/production/docker-entrypoint.sh');
});

afterEach(function (): void {
    foreach (glob($this->stubDir.'/*') ?: [] as $file) {
        unlink($file);
    }

    rmdir($this->stubDir);
});

it('exports the resolved default role before exec', function (): void {
    $process = Process::fromShellCommandline(sprintf(
        'env -u CONTAINER_ROLE PATH=%s sh %s',
        escapeshellarg($this->stubDir.':'.(string) getenv('PATH')),
        escapeshellarg($this->entrypoint),
    ));
    $process->run();

    expect($process->getExitCode())->toBe(0);
    expect($process->getOutput())->toContain('role=app');
});

it('exports the resolved role for other container roles', function (): void {
    $process = Process::fromShellCommandline(sprintf(
        'env CONTAINER_ROLE=queue-worker PATH=%s sh %s',
        escapeshellarg($this->stubDir.':'.(string) getenv('PATH')),
        escapeshellarg($this->entrypoint),
    ));
    $process->run();

    expect($process->getExitCode())->toBe(0);
    expect($process->getOutput())->toContain('role=queue-worker');
    expect($process->getOutput())->toContain('queue:work');
});
