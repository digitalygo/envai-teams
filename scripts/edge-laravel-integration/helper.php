<?php

declare(strict_types=1);

use App\Models\User;
use Illuminate\Auth\Notifications\VerifyEmail;
use Illuminate\Contracts\Console\Kernel;
use Illuminate\Support\Facades\DB;

const PUBLIC_HOST = 'edge-laravel.test';
const EDGE_BASE = 'http://edge:80';

function fail(string $message): never
{
    fwrite(STDERR, "FAIL: {$message}\n");
    exit(1);
}

function ok(string $message): void
{
    echo "ok: {$message}\n";
}

try {
    require '/var/www/html/vendor/autoload.php';

    $app = require '/var/www/html/bootstrap/app.php';
    $app->make(Kernel::class)->bootstrap();

    if (config('app.env') !== 'testing'
        || config('database.default') !== 'pgsql'
        || config('database.connections.pgsql.host') !== 'pgsql'
        || config('database.connections.pgsql.database') !== 'testing'
        || (string) (env('DB_URL') ?? '') !== ''
        || config('mail.default') !== 'array') {
        fail('runtime is not the disposable testing database with array mail');
    }
    $identity = DB::connection('pgsql')->getPdo()->query("SELECT current_database() AS db, current_user AS usr, inet_server_addr() AS addr, inet_server_port() AS port")->fetch(PDO::FETCH_ASSOC);
    if ($identity === false
        || ($identity['db'] ?? null) !== 'testing'
        || ($identity['usr'] ?? null) !== 'sail'
        || ($identity['addr'] ?? null) !== gethostbyname('pgsql')
        || (int) ($identity['port'] ?? 0) !== 5432) {
        fail('resolved database does not match the ephemeral pgsql service');
    }
    ok('runtime uses the disposable testing database with array mail');

    $user = User::factory()->unverified()->create([
        'email' => 'edge-laravel-'.bin2hex(random_bytes(4)).'@example.test',
    ]);

    if ($user->hasVerifiedEmail()) {
        fail('fixture user must start unverified');
    }

    $mailUrl = (new VerifyEmail)->toMail($user)->viewData['verificationUrl'] ?? '';
    $fragment = (string) (parse_url((string) $mailUrl)['fragment'] ?? '');
    parse_str($fragment, $fragmentParams);
    $signedUrl = (string) ($fragmentParams['verification_url'] ?? '');
    $parts = parse_url($signedUrl);

    if ($parts === false
        || ($parts['scheme'] ?? '') !== 'https'
        || ($parts['host'] ?? '') !== PUBLIC_HOST
        || isset($parts['port'])
        || ! str_starts_with((string) ($parts['path'] ?? ''), '/api/v1/auth/email/verify/')
        || ! str_contains((string) ($parts['query'] ?? ''), 'expires=')
        || ! str_contains((string) ($parts['query'] ?? ''), 'signature=')) {
        fail('verification url does not use the canonical https origin');
    }
    ok('verification url uses the canonical https origin');

    $request = static function (string $pathWithQuery): array {
        $ch = curl_init(EDGE_BASE.$pathWithQuery);
        curl_setopt_array($ch, [
            CURLOPT_RETURNTRANSFER => true,
            CURLOPT_FOLLOWLOCATION => false,
            CURLOPT_TIMEOUT => 15,
            CURLOPT_HEADER => true,
            CURLOPT_HTTPHEADER => [
                'Host: '.PUBLIC_HOST,
                'X-Forwarded-Proto: https',
                'X-Forwarded-Port: 443',
                'X-Forwarded-Host: '.PUBLIC_HOST,
            ],
        ]);
        $response = curl_exec($ch);

        if ($response === false) {
            fail('edge request failed');
        }

        $status = (int) curl_getinfo($ch, CURLINFO_RESPONSE_CODE);
        $headerSize = (int) curl_getinfo($ch, CURLINFO_HEADER_SIZE);
        curl_close($ch);

        $headers = [];

        foreach (explode("\r\n", substr($response, 0, $headerSize)) as $line) {
            if (str_contains($line, ':')) {
                [$name, $value] = explode(':', $line, 2);
                $headers[strtolower(trim($name))] = trim($value);
            }
        }

        return [$status, $headers, substr($response, $headerSize)];
    };

    [$status, $headers] = $request('/');

    if ($status !== 302 || ($headers['location'] ?? '') !== '/console/') {
        fail('root does not redirect to the same-origin console');
    }
    ok('root redirects to the console');

    foreach (['/admin', '/admin/login'] as $path) {
        [$status] = $request($path);
        if ($status !== 404) {
            fail('legacy admin route still exposed: '.$path);
        }
    }
    ok('legacy admin panel is not exposed');

    [$status, , $body] = $request($parts['path'].'?'.$parts['query']);
    $payload = json_decode($body, true);

    if ($status !== 200 || ! is_array($payload) || ($payload['data']['email_verified'] ?? null) !== true) {
        fail('signed verification request did not succeed');
    }
    ok('signed verification succeeded through the edge');

    if (! $user->fresh()->hasVerifiedEmail()) {
        fail('verification was not persisted');
    }
    ok('verification persisted in the disposable database');
} catch (Throwable $e) {
    fail('integration check failed ('.get_class($e).')');
}
