<?php

declare(strict_types=1);

namespace App\Rules;

use Illuminate\Validation\ValidationException;
use Symfony\Component\Yaml\Exception\ParseException;
use Symfony\Component\Yaml\Yaml;

final class WorkspaceSkillContent
{
    private const string DESCRIPTION_MESSAGE = 'Skill files must start with YAML frontmatter containing a non-blank description.';

    public static function isDefinitionPath(mixed $path): bool
    {
        return is_string($path) && preg_match('~\A/skills/[^/]+(?:/SKILL\.md)?\z~D', $path) === 1;
    }

    public static function requireDescription(string $path, string $content): void
    {
        if (! self::isDefinitionPath($path)) {
            return;
        }

        if (! SkillDescription::isValid(self::description($content))) {
            throw ValidationException::withMessages(['content' => [self::DESCRIPTION_MESSAGE]]);
        }
    }

    private static function description(string $content): mixed
    {
        if (! mb_check_encoding($content, 'UTF-8') || str_contains($content, "\0")) {
            return null;
        }

        if (str_starts_with($content, "\xef\xbb\xbf")) {
            $content = substr($content, 3);
        }

        if (preg_match('/\A---[ \t]*\r?\n/', $content, $opening) !== 1) {
            return null;
        }

        $start = strlen($opening[0]);
        if (preg_match('/^---[ \t]*(?:\r?\n|\z)/m', $content, $closing, PREG_OFFSET_CAPTURE, $start) !== 1
            || $closing[0][1] - $start > 8192) {
            return null;
        }

        try {
            $metadata = Yaml::parse(substr($content, $start, $closing[0][1] - $start), Yaml::PARSE_EXCEPTION_ON_INVALID_TYPE | Yaml::PARSE_EXCEPTION_ON_ALIAS);
        } catch (ParseException) {
            return null;
        }

        return is_array($metadata) ? ($metadata['description'] ?? null) : null;
    }
}
