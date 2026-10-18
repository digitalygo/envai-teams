<?php

declare(strict_types=1);

return [
    'enabled' => env('SCENARIO_TESTING_ENABLED', false),
    'manifest_path' => env('SCENARIO_FIXTURES_PATH', '/scenario/fixtures.json'),
    'controller_token_path' => env('SCENARIO_ADMIN_TOKEN_FILE', '/scenario/controller-token'),
    'control_plane_url' => 'http://127.0.0.1:18080',
    'gateway_url' => 'http://127.0.0.1:18081',
    'controller_url' => 'http://127.0.0.1:18082',
];
