<?php

declare(strict_types=1);

use Symfony\Component\Process\Process;

beforeEach(function (): void {
    $this->repositoryRoot = dirname(base_path(), 2);

    $probe = Process::fromShellCommandline('docker compose version');
    $probe->setTimeout(30);
    $probe->run();

    $this->dockerComposeAvailable = $probe->isSuccessful();
});

it('renders redis with no persistent mount and with persistence disabled', function (): void {
    if (! $this->dockerComposeAvailable) {
        $this->markTestSkipped('The docker compose CLI is required to render the development compose file.');
    }

    $process = Process::fromShellCommandline('docker compose -f compose.yaml config --format json')
        ->setWorkingDirectory($this->repositoryRoot)
        ->setTimeout(60);
    $process->run();

    expect($process->getExitCode())->toBe(0);

    $rendered = json_decode($process->getOutput(), true, 512, JSON_THROW_ON_ERROR);
    $redis = $rendered['services']['redis'] ?? null;

    expect($redis)->toBeArray();
    expect($redis['volumes'] ?? [])->toBe([]);
    expect($redis['command'] ?? null)->toBe(['redis-server', '--save', '', '--appendonly', 'no']);
    expect(array_keys($rendered['volumes'] ?? []))->not->toContain('sail-redis');
});
