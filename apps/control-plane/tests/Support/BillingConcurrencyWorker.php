<?php

declare(strict_types=1);

namespace Tests\Support;

use RuntimeException;
use Symfony\Component\Process\Process;

final class BillingConcurrencyWorker
{
    private function __construct(
        private readonly Process $process,
        private readonly string $directory,
        private readonly string $readyFile,
        private readonly string $goFile,
        private readonly string $resultFile,
    ) {}

    public static function start(array $payload): self
    {
        $directory = sys_get_temp_dir().'/envai-billing-concurrency-'.bin2hex(random_bytes(8));

        if (! mkdir($directory, 0700)) {
            throw new RuntimeException('Unable to create the billing concurrency worker directory.');
        }

        $payloadFile = $directory.'/payload.json';
        $readyFile = $directory.'/ready';
        $goFile = $directory.'/go';
        $resultFile = $directory.'/result';

        if (file_put_contents($payloadFile, json_encode($payload, JSON_THROW_ON_ERROR), LOCK_EX) === false) {
            throw new RuntimeException('Unable to write the billing concurrency payload.');
        }

        chmod($payloadFile, 0600);

        $script = <<<'PHP'
require 'vendor/autoload.php';
$app = require 'bootstrap/app.php';
$app->make(\Illuminate\Contracts\Console\Kernel::class)->bootstrap();
config(['billing.enabled' => true]);
$payload = json_decode((string) file_get_contents($argv[1]), true, flags: JSON_THROW_ON_ERROR);
file_put_contents($argv[2], (string) getmypid(), LOCK_EX);
while (! is_file($argv[3])) {
    usleep(10000);
}
try {
    $context = new \App\Services\Billing\Data\ReservationContext(
        $payload['company_id'],
        $payload['project_id'],
        $payload['api_key_id'],
        $payload['workspace_id'],
        null,
        $payload['turn_id'],
        'turn',
        $payload['turn_id'],
    );
    $source = new \App\Services\Billing\Data\ReservationSource(
        'ai_invocation',
        $payload['invocation_id'],
        $payload['owner_token'],
        null,
        null,
    );
    $reservation = app(\App\Services\Billing\BillingLedger::class)->reserve(
        $context,
        $source,
        $payload['max_amount'],
        $payload['idempotency_key'],
    );
    $result = json_encode(['ok' => true, 'id' => $reservation->id], JSON_THROW_ON_ERROR);
} catch (\App\Services\Billing\BillingException $exception) {
    $result = json_encode(['ok' => false, 'code' => $exception->errorCode], JSON_THROW_ON_ERROR);
} catch (\Throwable $exception) {
    $result = json_encode(['ok' => false, 'code' => 'worker_exception', 'class' => $exception::class], JSON_THROW_ON_ERROR);
}
file_put_contents($argv[4], $result, LOCK_EX);
PHP;

        $process = new Process(
            [PHP_BINARY, '-r', $script, $payloadFile, $readyFile, $goFile, $resultFile],
            base_path(),
            [
                'APP_ENV' => 'testing',
                'DB_DATABASE' => 'testing',
                'CACHE_STORE' => 'array',
                'MAIL_MAILER' => 'array',
                'SESSION_DRIVER' => 'array',
            ],
            null,
            20,
        );
        $process->start();

        return new self($process, $directory, $readyFile, $goFile, $resultFile);
    }

    public function waitUntilReady(): void
    {
        $deadline = microtime(true) + 10;

        while (! is_file($this->readyFile)) {
            if (! $this->process->isRunning() || microtime(true) > $deadline) {
                throw new RuntimeException('Billing concurrency worker did not become ready.');
            }

            usleep(10000);
        }
    }

    public function release(): void
    {
        file_put_contents($this->goFile, '1', LOCK_EX);
    }

    public function result(): array
    {
        $this->process->wait();

        if (! is_file($this->resultFile)) {
            throw new RuntimeException('Billing concurrency worker produced no result.');
        }

        return json_decode((string) file_get_contents($this->resultFile), true, flags: JSON_THROW_ON_ERROR);
    }

    public function stop(): void
    {
        if ($this->process->isRunning()) {
            $this->process->stop(1);
        }
    }

    public function cleanup(): void
    {
        $this->stop();

        foreach (glob($this->directory.'/*') ?: [] as $file) {
            @unlink($file);
        }

        @rmdir($this->directory);
    }
}
