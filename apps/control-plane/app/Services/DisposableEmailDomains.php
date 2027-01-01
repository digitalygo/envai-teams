<?php

declare(strict_types=1);

namespace App\Services;

use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Http;
use Illuminate\Validation\ValidationException;
use RuntimeException;
use Throwable;

final class DisposableEmailDomains
{
    public const SOURCE = 'https://raw.githubusercontent.com/disposable/disposable-email-domains/master/domains.txt';

    public const CACHE_KEY = 'security:disposable-email-domains:v1';

    private const MAX_BYTES = 8 * 1024 * 1024;

    private const REQUIRED_DOMAINS = ['guerrillamailblock.com', 'mailinator.com'];

    public function assertAllowed(string $email): void
    {
        if ($this->isBlocked($email)) {
            throw ValidationException::withMessages([
                'email' => ['Disposable email addresses are not allowed. Please use a permanent email address.'],
            ]);
        }
    }

    public function isBlocked(string $email): bool
    {
        $separator = strrpos(trim($email), '@');

        if ($separator === false) {
            return false;
        }

        $domain = $this->normalizeDomain(substr(trim($email), $separator + 1));

        if ($domain === null) {
            return false;
        }

        foreach ((array) config('disposable-email-domains.allowed_domains', []) as $allowed) {
            $allowedDomain = is_string($allowed) ? $this->normalizeDomain($allowed) : null;

            if ($allowedDomain !== null && $this->matchesDomainOrParent($domain, "\n".$allowedDomain."\n")) {
                return false;
            }
        }

        return $this->matchesDomainOrParent($domain, $this->currentSnapshot());
    }

    public function refresh(): int
    {
        $response = Http::connectTimeout(3)->timeout(15)
            ->withOptions(['allow_redirects' => false, 'stream' => true, 'read_timeout' => 5])
            ->get(self::SOURCE);
        $response->throw();

        if ($response->status() !== 200) {
            throw new RuntimeException('Unexpected disposable email domain list HTTP status.');
        }

        $body = $response->toPsrResponse()->getBody();
        $content = '';

        try {
            while (! $body->eof()) {
                $chunk = $body->read(65536);

                if ($chunk === '' || strlen($content) + strlen($chunk) > self::MAX_BYTES) {
                    throw new RuntimeException('Disposable email domain list is truncated or too large.');
                }

                $content .= $chunk;
            }
        } finally {
            $body->close();
        }

        $domains = explode("\n", trim(str_replace("\r\n", "\n", $content)));
        $unique = [];

        foreach ($domains as $domain) {
            if ($domain !== $this->normalizeDomain($domain) || ! str_contains($domain, '.')) {
                throw new RuntimeException('Disposable email domain list contains an invalid domain.');
            }

            $unique[$domain] = true;
        }

        $minimum = (int) floor(substr_count($this->currentSnapshot(), "\n") * 0.8);

        if (count($unique) < $minimum) {
            throw new RuntimeException('Disposable email domain list is unexpectedly small.');
        }

        foreach (self::REQUIRED_DOMAINS as $requiredDomain) {
            if (! isset($unique[$requiredDomain])) {
                throw new RuntimeException('Disposable email domain list is missing a required entry.');
            }
        }

        $snapshot = "\n".implode("\n", array_keys($unique))."\n";
        $compressed = gzencode($snapshot);

        if ($compressed === false || ! Cache::forever(self::CACHE_KEY, base64_encode($compressed))) {
            throw new RuntimeException('Unable to store the disposable email domain list.');
        }

        return count($unique);
    }

    private function currentSnapshot(): string
    {
        try {
            $cached = Cache::get(self::CACHE_KEY);
            $compressed = is_string($cached) ? base64_decode($cached, true) : false;
            $snapshot = $compressed !== false ? @gzdecode($compressed, self::MAX_BYTES) : false;

            if ($snapshot !== false && $this->containsRequiredDomains($snapshot)) {
                return $snapshot;
            }
        } catch (Throwable) {
        }

        $snapshot = file_get_contents(resource_path('disposable-email-domains/domains.txt'));

        if ($snapshot === false) {
            throw new RuntimeException('Bundled disposable email domain list is unavailable.');
        }

        return "\n".trim($snapshot)."\n";
    }

    private function containsRequiredDomains(string $snapshot): bool
    {
        foreach (self::REQUIRED_DOMAINS as $domain) {
            if (! str_contains($snapshot, "\n".$domain."\n")) {
                return false;
            }
        }

        return true;
    }

    private function normalizeDomain(string $domain): ?string
    {
        $domain = rtrim(strtolower(trim($domain)), '.');
        if ($domain === '') {
            return null;
        }

        $normalized = idn_to_ascii($domain, IDNA_DEFAULT, INTL_IDNA_VARIANT_UTS46);

        if ($normalized === false || ! filter_var($normalized, FILTER_VALIDATE_DOMAIN, FILTER_FLAG_HOSTNAME)) {
            return null;
        }

        return strtolower($normalized);
    }

    private function matchesDomainOrParent(string $domain, string $snapshot): bool
    {
        while (str_contains($domain, '.')) {
            if (str_contains($snapshot, "\n".$domain."\n")) {
                return true;
            }

            $domain = substr($domain, strpos($domain, '.') + 1);
        }

        return false;
    }
}
