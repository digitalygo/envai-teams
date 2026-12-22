<?php

declare(strict_types=1);

use Symfony\Component\Yaml\Yaml;

function deploymentFile(string $relative): string
{
    $candidates = [
        dirname(base_path(), 2).'/'.$relative,
        '/opt/envai/'.$relative,
    ];

    foreach ($candidates as $candidate) {
        if (is_file($candidate)) {
            return $candidate;
        }
    }

    return $candidates[0];
}

describe('cron deployment configuration', function (): void {
    it('passes the cron service secret and versioned defaults to every control plane process', function (): void {
        $path = deploymentFile('compose.yaml');

        expect(is_file($path))->toBeTrue();

        $compose = Yaml::parseFile($path);
        $services = $compose['services'];

        foreach (['control-plane', 'scheduler', 'queue-worker', 'gateway'] as $service) {
            expect($services[$service]['environment']['ENVAI_CRON_SERVICE_SECRET'] ?? null)
                ->toBe('${ENVAI_CRON_SERVICE_SECRET:-}');
        }

        foreach (['control-plane', 'scheduler', 'queue-worker'] as $service) {
            expect($services[$service]['environment']['CHAT_CRON_MAX_DURATION_DAYS'] ?? null)->toBe('30')
                ->and($services[$service]['environment']['CRON_GATEWAY_URL'] ?? null)->toBe('${CRON_GATEWAY_URL:-http://gateway:8081}');
        }

        expect($services['gateway']['environment']['CRON_CONTROL_PLANE_URL'] ?? null)->toBe('${CRON_CONTROL_PLANE_URL:-}');
    });

    it('keeps the cron service secret in the dotenv example without defaults', function (): void {
        $path = deploymentFile('.env.example');

        expect(is_file($path))->toBeTrue();

        $contents = file_get_contents($path);
        expect($contents)->toBeString();

        expect($contents)->toContain('ENVAI_CRON_SERVICE_SECRET=')
            ->not->toContain('CHAT_CRON_MAX_DURATION_DAYS')
            ->not->toContain('CRON_GATEWAY_URL')
            ->not->toContain('CRON_CONTROL_PLANE_URL');
    });

    it('blocks internal cron paths at the edge before any upstream handler', function (): void {
        $path = deploymentFile('infra/edge/Caddyfile');

        expect(is_file($path))->toBeTrue();

        $caddy = file_get_contents($path);
        expect($caddy)->toBeString();

        expect($caddy)->toContain('@internal path /internal /internal/*')
            ->toContain('respond "Not Found" 404');

        $internal = strpos($caddy, '@internal path');
        $execution = strpos($caddy, '@execution path');
        $control = strpos($caddy, '@control_plane path');

        expect($internal)->toBeInt()
            ->and($execution)->toBeInt()
            ->and($control)->toBeInt()
            ->and($internal)->toBeLessThan($execution)
            ->and($internal)->toBeLessThan($control);
    });
});
