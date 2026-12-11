<?php

declare(strict_types=1);

namespace Tests\Support;

use RuntimeException;
use Symfony\Component\Process\Process;

final class BillingMedianConcurrencyWorker
{
    private function __construct(
        private readonly Process $process,
        private readonly string $directory,
        private readonly string $readyFile,
        private readonly string $goFile,
        private readonly string $resultFile,
    ) {}

    public static function start(array $attempts): self
    {
        $directory = sys_get_temp_dir().'/envai-billing-median-concurrency-'.bin2hex(random_bytes(8));

        if (! mkdir($directory, 0700)) {
            throw new RuntimeException('Unable to create the billing median concurrency worker directory.');
        }

        $payloadFile = $directory.'/payload.json';
        $readyFile = $directory.'/ready';
        $goFile = $directory.'/go';
        $resultFile = $directory.'/result';

        if (file_put_contents($payloadFile, json_encode(['attempts' => $attempts], JSON_THROW_ON_ERROR), LOCK_EX) === false) {
            throw new RuntimeException('Unable to write the billing median concurrency payload.');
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
$results = [];
foreach ($payload['attempts'] as $attempt) {
    try {
        if (isset($attempt['payload'])) {
            $reservation = app(\App\Services\Billing\Internal\BillingInternalService::class)->reserve($attempt['payload']);
            $results[] = ['ok' => true, 'id' => $reservation['reservation_id']];
            continue;
        }
        $invocation = \App\Models\AiInvocation::query()->whereKey($attempt['invocation_id'])->firstOrFail();
        $quote = app(\App\Services\Billing\Internal\Quote\InvocationQuoteService::class)->quote($invocation);
        $context = new \App\Services\Billing\Data\ReservationContext(
            $attempt['company_id'],
            $attempt['project_id'],
            $attempt['api_key_id'],
            $attempt['workspace_id'],
            null,
            $attempt['turn_id'],
            'turn',
            $attempt['turn_id'],
        );
        $source = new \App\Services\Billing\Data\ReservationSource(
            'ai_invocation',
            $attempt['invocation_id'],
            $attempt['owner_token'],
            null,
            null,
        );
        $reservation = app(\App\Services\Billing\BillingLedger::class)->reserve(
            $context,
            $source,
            $quote->maximumAmount,
            $attempt['idempotency_key'],
        );
        $results[] = ['ok' => true, 'id' => $reservation->id];
    } catch (\App\Services\Billing\BillingException $exception) {
        $results[] = ['ok' => false, 'code' => $exception->errorCode];
    } catch (\Throwable $exception) {
        $results[] = ['ok' => false, 'code' => 'worker_exception', 'class' => $exception::class];
    }
}
file_put_contents($argv[4], json_encode($results, JSON_THROW_ON_ERROR), LOCK_EX);
PHP;

        $process = new Process(
            [PHP_BINARY, '-r', $script, $payloadFile, $readyFile, $goFile, $resultFile],
            base_path(),
            [
                'APP_ENV' => 'testing',
                'DB_DATABASE' => 'testing',
                'CACHE_STORE' => 'database',
                'MAIL_MAILER' => 'array',
                'SESSION_DRIVER' => 'array',
            ],
            null,
            60,
        );
        $process->start();

        return new self($process, $directory, $readyFile, $goFile, $resultFile);
    }

    public function waitUntilReady(): void
    {
        $deadline = microtime(true) + 10;

        while (! is_file($this->readyFile)) {
            if (! $this->process->isRunning() || microtime(true) > $deadline) {
                throw new RuntimeException('Billing median concurrency worker did not become ready.');
            }

            usleep(10000);
        }
    }

    public function release(): void
    {
        file_put_contents($this->goFile, '1', LOCK_EX);
    }

    public function results(): array
    {
        $this->process->wait();

        if (! is_file($this->resultFile)) {
            throw new RuntimeException('Billing median concurrency worker produced no result.');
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
