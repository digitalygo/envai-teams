<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

final class PreserveWikiRawDescriptionWhitespace
{
    private const PATH = 'api/v1/internal/wiki/dispatch';

    private const ACTION_FIELDS = [
        'complete_source_summary' => ['description'],
        'create_category_with_raw' => ['entry_description'],
        'upsert_raw_reference' => ['description'],
    ];

    public function handle(Request $request, Closure $next): Response
    {
        if (! $request->isMethod('POST') || ! $request->is(self::PATH) || ! $request->isJson()) {
            return $next($request);
        }

        $payload = json_decode($request->getContent(), true);
        $action = $request->input('action');
        $fields = is_string($action) ? (self::ACTION_FIELDS[$action] ?? []) : [];
        $rawArguments = is_array($payload) ? ($payload['arguments'] ?? null) : null;
        $arguments = $request->input('arguments');
        if ($fields === [] || ! is_array($rawArguments) || ! is_array($arguments)) {
            return $next($request);
        }

        foreach ($fields as $field) {
            if (array_key_exists($field, $rawArguments)) {
                $arguments[$field] = $rawArguments[$field];
            }
        }

        $request->merge(['arguments' => $arguments]);

        return $next($request);
    }
}
