<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Services\DisposableEmailDomains;
use Illuminate\Console\Command;
use Throwable;

final class RefreshDisposableEmailDomains extends Command
{
    protected $signature = 'security:refresh-disposable-email-domains';

    protected $description = 'Refresh the disposable email domain blocklist';

    public function handle(DisposableEmailDomains $domains): int
    {
        try {
            $count = $domains->refresh();
        } catch (Throwable) {
            $this->error('Disposable email domain list refresh failed; retaining last-known-good data.');

            return self::FAILURE;
        }

        $this->info(sprintf('Refreshed %d disposable email domains.', $count));

        return self::SUCCESS;
    }
}
