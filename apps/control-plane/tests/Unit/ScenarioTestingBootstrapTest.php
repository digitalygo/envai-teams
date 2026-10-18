<?php

declare(strict_types=1);

use Illuminate\Support\Facades\File;

beforeEach(function (): void {
    $this->bootstrapDirectory = sys_get_temp_dir().'/envai-bootstrap-'.bin2hex(random_bytes(8));
    mkdir($this->bootstrapDirectory, 0700);
});

afterEach(function (): void {
    File::deleteDirectory($this->bootstrapDirectory);
});

function runScenarioBootstrap(string $directory): void
{
    $argv = ['bootstrap.php', $directory];
    $oldUmask = umask();

    try {
        require base_path('../../scripts/scenario-testing/bootstrap.php');
    } finally {
        umask($oldUmask);
    }
}

it('creates fresh private secrets and leaves them stable on restart', function (): void {
    runScenarioBootstrap($this->bootstrapDirectory);
    $files = File::files($this->bootstrapDirectory);
    $original = [];

    foreach ($files as $file) {
        expect(fileperms($file->getPathname()) & 0777)->toBe(0600);
        $original[$file->getFilename()] = file_get_contents($file->getPathname());
    }

    expect($original)->toHaveCount(8)
        ->and(strlen(trim($original['controller-token'])))->toBe(64)
        ->and(strlen(base64_decode(trim($original['execution-signing-kek']), true)))->toBe(32)
        ->and($original['app-key'])->toStartWith('base64:')
        ->and($original['database-password'])->not->toBe($original['runtime-database-password'])
        ->and($original['database-url'])->toContain('postgres://scenario_gateway:')->toContain('@pgbouncer:6432/scenario')
        ->and($original['pgbouncer.ini'])->toContain('pool_mode = transaction')
        ->and(fileperms($this->bootstrapDirectory) & 0777)->toBe(0700);

    runScenarioBootstrap($this->bootstrapDirectory);

    foreach ($original as $name => $value) {
        expect(file_get_contents($this->bootstrapDirectory.'/'.$name))->toBe($value);
    }
});

it('does not accept a missing private volume', function (): void {
    expect(fn () => runScenarioBootstrap($this->bootstrapDirectory.'/absent'))->toThrow(RuntimeException::class, 'not writable');
});

it('does not read secret files through symbolic links', function (): void {
    file_put_contents($this->bootstrapDirectory.'/target', 'synthetic');
    symlink($this->bootstrapDirectory.'/target', $this->bootstrapDirectory.'/database-password');

    expect(fn () => runScenarioBootstrap($this->bootstrapDirectory))->toThrow(RuntimeException::class, 'symbolic links');
});

it('refuses public secret files', function (): void {
    file_put_contents($this->bootstrapDirectory.'/database-password', 'synthetic');
    chmod($this->bootstrapDirectory.'/database-password', 0644);

    expect(fn () => runScenarioBootstrap($this->bootstrapDirectory))->toThrow(RuntimeException::class, '0600');
});

it('refuses empty secret files', function (): void {
    file_put_contents($this->bootstrapDirectory.'/database-password', '');
    chmod($this->bootstrapDirectory.'/database-password', 0600);

    expect(fn () => runScenarioBootstrap($this->bootstrapDirectory))->toThrow(RuntimeException::class, 'empty');
});
