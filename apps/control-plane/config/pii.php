<?php

declare(strict_types=1);

return [
    'retention_days' => max(1, (int) env('PII_DICTIONARY_RETENTION_DAYS', 14)),
    'dictionary' => [
        'max_entries' => 10000,
        'max_key_length' => 255,
        'max_value_length' => 4096,
        'max_total_value_length' => 1048576,
    ],
];
