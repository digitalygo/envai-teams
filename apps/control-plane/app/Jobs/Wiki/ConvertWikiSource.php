<?php

declare(strict_types=1);

namespace App\Jobs\Wiki;

use App\Services\Wiki\Conversion\ConversionRunner;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Queue\Queueable;

final class ConvertWikiSource implements ShouldQueue
{
    use Queueable;

    public int $tries = 1;

    public int $timeout = 0;

    public function __construct(public readonly string $conversionJobId) {}

    public static function hasDurableQueue(): bool
    {
        $connection = config('queue.default');

        return is_string($connection) && in_array(config('queue.connections.'.$connection.'.driver'), ['database', 'redis', 'sqs', 'beanstalkd'], true);
    }

    public static function dispatchDurably(string $conversionJobId): bool
    {
        if (! self::hasDurableQueue()) {
            return false;
        }
        self::dispatch($conversionJobId)->onConnection(config('queue.default'))->afterCommit();

        return true;
    }

    public function handle(ConversionRunner $runner): void
    {
        $runner->run($this->conversionJobId);
    }
}
