<?php

declare(strict_types=1);

use Symfony\Component\Yaml\Yaml;

function deploymentCompactionComposePath(): string
{
    $candidates = [
        dirname(base_path(), 2).'/compose.yaml',
        '/opt/envai/compose.yaml',
    ];

    foreach ($candidates as $candidate) {
        if (is_file($candidate)) {
            return $candidate;
        }
    }

    return $candidates[0];
}

it('declares the gateway compaction threshold with the 65 percent default', function (): void {
    $path = deploymentCompactionComposePath();

    expect(is_file($path))->toBeTrue();

    $compose = Yaml::parseFile($path);

    expect($compose['services']['gateway']['environment']['CHAT_COMPACTION_THRESHOLD'] ?? null)
        ->toBe('${CHAT_COMPACTION_THRESHOLD:-0.65}');
});
