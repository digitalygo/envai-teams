<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Notifications\CompanyInvitationNotification;

it('defaults to the console acceptance route and delivers invitation tokens in the URL fragment', function (): void {
    $names = ['APP_URL', 'ENVAI_INVITATION_LANDING_URL'];
    $originalLandingUrl = config('envai.invitations.landing_url');
    $original = [];

    foreach ($names as $name) {
        $original[$name] = [
            'process' => getenv($name),
            'env_exists' => array_key_exists($name, $_ENV),
            'env' => $_ENV[$name] ?? null,
            'server_exists' => array_key_exists($name, $_SERVER),
            'server' => $_SERVER[$name] ?? null,
        ];

        putenv($name);
        unset($_ENV[$name], $_SERVER[$name]);
    }

    try {
        $appUrl = 'https://app.example.test/base///';
        putenv('APP_URL='.$appUrl);
        $_ENV['APP_URL'] = $appUrl;
        $_SERVER['APP_URL'] = $appUrl;

        $defaultConfig = require config_path('envai.php');

        expect($defaultConfig['invitations']['landing_url'])
            ->toBe('https://app.example.test/base/console/invitations/accept');

        $override = 'https://custom.example.test/console/invitations/accept/#';
        putenv('ENVAI_INVITATION_LANDING_URL='.$override);
        $_ENV['ENVAI_INVITATION_LANDING_URL'] = $override;
        $_SERVER['ENVAI_INVITATION_LANDING_URL'] = $override;

        $customConfig = require config_path('envai.php');
        config(['envai.invitations.landing_url' => $customConfig['invitations']['landing_url']]);

        expect($customConfig['invitations']['landing_url'])->toBe($override);

        $token = 'invitation token/+';
        $mail = (new CompanyInvitationNotification(
            $token,
            'Example company',
            CompanyRole::User,
            now(),
        ))->toMail(new stdClass);
        $url = $mail->actionUrl;
        $parsedUrl = parse_url($url);

        expect($parsedUrl['path'])->toBe('/console/invitations/accept/')
            ->and($parsedUrl['query'] ?? null)->toBeNull()
            ->and($parsedUrl['fragment'])->toBe('token=invitation%20token%2F%2B');
    } finally {
        config(['envai.invitations.landing_url' => $originalLandingUrl]);

        foreach ($original as $name => $values) {
            if ($values['process'] === false) {
                putenv($name);
            } else {
                putenv($name.'='.$values['process']);
            }

            if ($values['env_exists']) {
                $_ENV[$name] = $values['env'];
            } else {
                unset($_ENV[$name]);
            }

            if ($values['server_exists']) {
                $_SERVER[$name] = $values['server'];
            } else {
                unset($_SERVER[$name]);
            }
        }
    }
});
