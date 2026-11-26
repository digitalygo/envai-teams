<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Services\ChatCron\ChatCronScanner;
use App\Services\ChatCron\CronServiceSignature;
use Illuminate\Console\Command;
use Illuminate\Support\Facades\Schema;

final class ScanDueChatCrons extends Command
{
    private const CRON_TABLES = ['chat_crons', 'chat_cron_occurrences', 'chat_cron_guards'];

    protected $signature = 'chat-crons:scan';

    protected $description = 'Materialize due chat cron occurrences and dispatch their deliveries';

    public function handle(): int
    {
        $tablesPresent = array_map(static fn (string $table): bool => Schema::hasTable($table), self::CRON_TABLES);

        if (! in_array(true, $tablesPresent, true)) {
            return self::SUCCESS;
        }

        if (in_array(false, $tablesPresent, true)) {
            $this->components->error('The chat cron schema is incomplete; scanning is disabled.');

            return self::FAILURE;
        }

        if (! CronServiceSignature::fromConfig()->configured()) {
            return self::SUCCESS;
        }

        app(ChatCronScanner::class)->scan();

        return self::SUCCESS;
    }
}
