<?php

declare(strict_types=1);

use Illuminate\Support\Str;

it('handles concurrent health requests without blocking when one worker is busy under PHP_CLI_SERVER_WORKERS=4', function (): void {
    if (DIRECTORY_SEPARATOR === '\\') {
        $this->markTestSkipped('PHP_CLI_SERVER_WORKERS requires POSIX fork.');
    }

    $socket = @stream_socket_server('tcp://127.0.0.1:0', $errno, $errstr);
    expect($socket)->not->toBeFalse();
    $address = stream_socket_get_name($socket, false);
    fclose($socket);

    $port = (int) explode(':', (string) $address)[1];
    $routerPath = sys_get_temp_dir().'/envai_http_concurrency_'.Str::random(8).'.php';

    file_put_contents($routerPath, <<<'PHP'
<?php
$uri = $_SERVER['REQUEST_URI'] ?? '/';
if ($uri === '/slow') {
    usleep(1200000);
    header('Content-Type: application/json');
    echo json_encode(['status' => 'slow-done', 'pid' => getmypid()]);
    return;
}
if ($uri === '/up') {
    header('Content-Type: application/json');
    echo json_encode(['status' => 'ok', 'pid' => getmypid()]);
    return;
}
http_response_code(404);
PHP);

    $descriptors = [
        0 => ['pipe', 'r'],
        1 => ['pipe', 'w'],
        2 => ['pipe', 'w'],
    ];

    $command = sprintf(
        'PHP_CLI_SERVER_WORKERS=4 exec %s -S 127.0.0.1:%d %s',
        escapeshellarg(PHP_BINARY),
        $port,
        escapeshellarg($routerPath),
    );

    $process = proc_open(['sh', '-c', $command], $descriptors, $pipes);

    expect(is_resource($process))->toBeTrue();

    try {
        $ready = false;
        $deadline = microtime(true) + 3.0;
        while (microtime(true) < $deadline) {
            $probe = @fsockopen('127.0.0.1', $port, $errno, $errstr, 0.1);
            if (is_resource($probe)) {
                fclose($probe);
                $ready = true;
                break;
            }
            usleep(50000);
        }

        expect($ready)->toBeTrue();
        usleep(200000);

        $slowPipe = popen(sprintf('curl -s http://127.0.0.1:%d/slow', $port), 'r');
        expect(is_resource($slowPipe))->toBeTrue();
        usleep(100000);

        $t0 = microtime(true);
        $fastResponses = [];
        for ($i = 0; $i < 3; $i++) {
            $body = @file_get_contents(sprintf('http://127.0.0.1:%d/up', $port));
            $fastResponses[] = is_string($body) ? json_decode($body, true) : null;
        }
        $fastElapsed = microtime(true) - $t0;

        $slowBody = stream_get_contents($slowPipe);
        pclose($slowPipe);
        $slowDecoded = is_string($slowBody) ? json_decode($slowBody, true) : null;

        expect($slowDecoded['status'] ?? null)->toBe('slow-done')
            ->and($fastElapsed)->toBeLessThan(0.5);

        foreach ($fastResponses as $fast) {
            expect($fast['status'] ?? null)->toBe('ok');
        }
    } finally {
        foreach ($pipes as $pipe) {
            if (is_resource($pipe)) {
                fclose($pipe);
            }
        }
        if (is_resource($process)) {
            proc_terminate($process, 15);
            proc_close($process);
        }
        @unlink($routerPath);
    }
});
