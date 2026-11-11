<?php

declare(strict_types=1);

return [
    'exa' => [
        'operations' => [
            'search' => [
                'id' => 'exa-search',
                'version' => 'exa-public-2026-11-v1',
                'unit' => 'requests',
                'currency' => 'USD',
                'unit_price' => '0.205',
                'max_units' => '1',
            ],
            'contents' => [
                'id' => 'exa-contents',
                'version' => 'exa-public-2026-11-v1',
                'unit' => 'requests',
                'currency' => 'USD',
                'unit_price' => '0.030',
                'max_units' => '1',
            ],
        ],
    ],
    'sprites' => [
        'operations' => [
            'sprite_exec' => [
                'id' => 'fly-sprite-exec',
                'version' => 'fly-2026-11-walltime-halfup12-v1',
                'currency' => 'USD',
                'cpu_ms_price' => '0.000000010694',
                'ram_gb_ms_price' => '0.000000006076',
                'max_cpu_ms' => '300000',
                'max_ram_gb_ms' => '150000',
                'approximation' => [
                    'basis' => 'temporary_wall_time_1cpu_512mb_v1',
                    'storage' => 'omitted',
                    'provider_reported' => false,
                ],
            ],
            'sprite_session' => [
                'id' => 'fly-sprite-session',
                'version' => 'fly-2026-11-walltime-halfup12-v1',
                'currency' => 'USD',
                'cpu_ms_price' => '0.000000010694',
                'ram_gb_ms_price' => '0.000000006076',
                'max_cpu_ms' => '300000',
                'max_ram_gb_ms' => '150000',
                'approximation' => [
                    'basis' => 'temporary_wall_time_1cpu_512mb_v1',
                    'storage' => 'omitted',
                    'provider_reported' => false,
                ],
            ],
        ],
    ],
];
