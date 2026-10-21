<?php

declare(strict_types=1);

namespace Tests\Support;

use Illuminate\Support\Facades\DB;
use RuntimeException;
use Symfony\Component\Process\Process;

final class ImageGenerationIdempotencyAdmissionWorker
{
    private function __construct(
        private readonly Process $process,
        private readonly string $directory,
        private readonly string $readyFile,
        private readonly string $resultFile,
    ) {}

    public static function start(array $payload): self
    {
        $directory = sys_get_temp_dir().'/envai-image-idempotency-'.bin2hex(random_bytes(8));

        if (! mkdir($directory, 0700)) {
            throw new RuntimeException('Unable to create the isolated image idempotency worker directory.');
        }

        $payloadFile = $directory.'/payload.json';
        $readyFile = $directory.'/ready';
        $resultFile = $directory.'/result';

        if (file_put_contents($payloadFile, json_encode($payload, JSON_THROW_ON_ERROR), LOCK_EX) === false) {
            throw new RuntimeException('Unable to write the isolated image idempotency worker payload.');
        }

        chmod($payloadFile, 0600);

        $script = <<<'PHP'
require 'vendor/autoload.php';
$app = require 'bootstrap/app.php';
$app->make(\Illuminate\Contracts\Console\Kernel::class)->bootstrap();
$payload = json_decode((string) file_get_contents($argv[1]), true, flags: JSON_THROW_ON_ERROR);
\Illuminate\Support\Facades\Bus::fake();
$pid = \Illuminate\Support\Facades\DB::selectOne('SELECT pg_backend_pid() AS pid')->pid;
file_put_contents($argv[2], (string) $pid, LOCK_EX);
try {
    \Illuminate\Support\Facades\DB::selectOne(
        'SELECT pg_advisory_lock_shared(?, ?)',
        $payload['barrier'],
    );
    \Illuminate\Support\Facades\DB::selectOne(
        'SELECT pg_advisory_unlock_shared(?, ?)',
        $payload['barrier'],
    );
    $requestPayload = $payload['request'];
    $context = \App\Services\Tenancy\ProjectContext::forJob(
        $payload['project_id'],
        $payload['api_key_id'],
        null,
    );
    $app->instance(\App\Services\Tenancy\ProjectContext::class, $context);
    $server = [
        'HTTP_ACCEPT' => 'application/json',
        'HTTP_X_ENVAI_CONTRACT_VERSION' => '3',
        'HTTP_IDEMPOTENCY_KEY' => $payload['idempotency_key'],
        'CONTENT_TYPE' => 'application/json',
    ];
    $httpRequest = \Illuminate\Http\Request::create(
        '/api/v1/images/generations',
        'POST',
        [],
        [],
        [],
        $server,
        json_encode($requestPayload, JSON_THROW_ON_ERROR),
    );
    $formRequest = \App\Http\Requests\v1\Image\GenerateRequest::createFrom($httpRequest);
    $formRequest->setContainer($app)->setRedirector($app->make(\Illuminate\Routing\Redirector::class));
    $formRequest->validateResolved();
    $response = app(\App\Http\Middleware\GuardProjectContent::class)->handle(
        $httpRequest,
        function () use ($formRequest, $httpRequest): \Symfony\Component\HttpFoundation\Response {
            return app(\App\Actions\v1\Image\Generate::class)
                ->asController($formRequest)
                ->toResponse($httpRequest);
        },
    );
    $body = json_decode((string) $response->getContent(), true);
    $sessionLockReleased = (int) \Illuminate\Support\Facades\DB::selectOne(
        'SELECT CASE WHEN pg_advisory_unlock(hashtext(?), hashtext(?)) THEN 1 ELSE 0 END AS released',
        [
            'image-generation-idempotency',
            $payload['project_id'].':'.hash('sha256', $payload['idempotency_key']),
        ],
    )->released === 0;
    $result = [
        'status' => $response->getStatusCode(),
        'id' => $body['data']['id'] ?? null,
        'api_key_id' => \App\Models\ImageGenerationRequestRecord::query()->whereKey($body['data']['id'] ?? '')->value('api_key_id'),
        'jobs' => \Illuminate\Support\Facades\Bus::dispatched(\App\Jobs\AI\SubmitSynchronousImageGeneration::class)->count(),
        'session_lock_released' => $sessionLockReleased,
    ];
} catch (\Throwable $exception) {
    if (\Illuminate\Support\Facades\DB::transactionLevel() > 0) {
        \Illuminate\Support\Facades\DB::rollBack();
    }
    $result = ['exception' => $exception::class];
}
file_put_contents($argv[3], json_encode($result, JSON_THROW_ON_ERROR), LOCK_EX);
PHP;

        $process = new Process(
            [PHP_BINARY, '-r', $script, $payloadFile, $readyFile, $resultFile],
            base_path(),
            [
                'APP_ENV' => 'testing',
                'DB_DATABASE' => 'testing',
                'CACHE_STORE' => 'array',
                'ENVAI_MEDIA_ENCRYPTION_ENABLED' => 'true',
                'ENVAI_MEDIA_KEY_PREFIX' => $payload['media_key_prefix'],
                'MAIL_MAILER' => 'array',
                'SESSION_DRIVER' => 'array',
            ],
            null,
            45,
        );
        $process->start();

        return new self($process, $directory, $readyFile, $resultFile);
    }

    public static function waitAtSqlBarrier(array $workers): void
    {
        $deadline = microtime(true) + 20;

        do {
            $pids = array_values(array_filter(array_map(
                static fn (self $worker): ?int => $worker->pid(),
                $workers,
            )));

            if (count($pids) === count($workers)) {
                $waiters = DB::table('pg_stat_activity')
                    ->whereIn('pid', $pids)
                    ->where('wait_event_type', 'Lock')
                    ->count();

                if ($waiters === count($workers)) {
                    return;
                }
            }

            foreach ($workers as $worker) {
                if (! $worker->isRunning()) {
                    throw new RuntimeException('An image idempotency worker exited before reaching the SQL barrier.');
                }
            }

            usleep(25000);
        } while (microtime(true) < $deadline);

        throw new RuntimeException('Image idempotency workers did not reach the SQL barrier.');
    }

    public function pid(): ?int
    {
        if (! is_file($this->readyFile)) {
            return null;
        }

        return (int) file_get_contents($this->readyFile);
    }

    public function isRunning(): bool
    {
        return $this->process->isRunning();
    }

    public function wait(): void
    {
        $this->process->wait();
    }

    public function exitCode(): ?int
    {
        return $this->process->getExitCode();
    }

    public function result(): ?array
    {
        if (! is_file($this->resultFile)) {
            return null;
        }

        $result = json_decode((string) file_get_contents($this->resultFile), true);

        return is_array($result) ? $result : null;
    }

    public function stop(): void
    {
        if ($this->process->isRunning()) {
            $this->process->stop();
        }
    }

    public function cleanup(): void
    {
        $this->stop();

        foreach ([$this->directory.'/payload.json', $this->readyFile, $this->resultFile] as $path) {
            if (is_file($path)) {
                unlink($path);
            }
        }

        if (is_dir($this->directory)) {
            rmdir($this->directory);
        }
    }
}
