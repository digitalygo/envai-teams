<?php

declare(strict_types=1);

$directory = $argv[1] ?? '/scenario';

if (! is_dir($directory) || is_link($directory) || ! is_writable($directory)) {
    throw new RuntimeException('The private scenario volume is not writable.');
}

chmod($directory, 0700);
umask(0077);

$scenarioSecret = static function (string $directory, string $name, callable $generate): string {
    $path = $directory.'/'.$name;

    if (is_link($path)) {
        throw new RuntimeException('Scenario secret files must not be symbolic links.');
    }

    if (is_file($path)) {
        if ((fileperms($path) & 0077) !== 0) {
            throw new RuntimeException('Scenario secret files must have mode 0600.');
        }

        $value = file_get_contents($path);

        if ($value === false || trim($value) === '') {
            throw new RuntimeException('A scenario secret file is empty or unreadable.');
        }

        return trim($value);
    }

    $value = $generate();
    $stream = fopen($path, 'x');

    if ($stream === false || fwrite($stream, $value."\n") !== strlen($value) + 1) {
        throw new RuntimeException('Unable to write a private scenario secret.');
    }

    fclose($stream);

    return $value;
};

$scenarioSecret($directory, 'database-password', fn (): string => bin2hex(random_bytes(32)));
$runtimePassword = $scenarioSecret($directory, 'runtime-database-password', fn (): string => bin2hex(random_bytes(32)));
$scenarioSecret($directory, 'app-key', fn (): string => 'base64:'.base64_encode(random_bytes(32)));
$scenarioSecret($directory, 'execution-signing-kek', fn (): string => base64_encode(random_bytes(32)));
$scenarioSecret($directory, 'controller-token', fn (): string => bin2hex(random_bytes(32)));
$scenarioSecret($directory, 'database-url', fn (): string => 'postgres://scenario_gateway:'.$runtimePassword.'@pgbouncer:6432/scenario?sslmode=disable');
$scenarioSecret($directory, 'pgbouncer-users.txt', fn (): string => '"scenario_gateway" "'.$runtimePassword.'"');
$scenarioSecret($directory, 'pgbouncer.ini', fn (): string => implode("\n", [
    '[databases]',
    'scenario = host=pgsql port=5432 dbname=scenario',
    '[pgbouncer]',
    'listen_addr = 0.0.0.0',
    'listen_port = 6432',
    'auth_type = scram-sha-256',
    'auth_file = /scenario/pgbouncer-users.txt',
    'pool_mode = transaction',
    'max_client_conn = 100',
    'default_pool_size = 20',
    'pidfile = /tmp/pgbouncer.pid',
    'log_connections = 0',
    'log_disconnections = 0',
]));
