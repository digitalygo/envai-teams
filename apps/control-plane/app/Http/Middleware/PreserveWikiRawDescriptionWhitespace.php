<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use App\Rules\WorkspaceSkillContent;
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
        if (! $request->isJson()) {
            return $next($request);
        }

        if ($this->isProjectSkillRequest($request)) {
            $payload = json_decode($request->getContent(), true);

            if (is_array($payload)) {
                $request->merge(array_intersect_key($payload, array_flip(['content', 'description'])));
            }

            return $next($request);
        }

        if (in_array($request->method(), ['POST', 'PUT'], true)
            && preg_match('/\Aapi\/v1\/workspaces\/[^\/]+\/files\z/D', $request->path()) === 1
            && WorkspaceSkillContent::isDefinitionPath($request->input('path'))) {
            $payload = json_decode($request->getContent(), true);

            if (is_array($payload) && array_key_exists('content', $payload)) {
                $request->merge(['content' => $payload['content']]);
            }

            return $next($request);
        }

        if (! $request->isMethod('POST') || ! $request->is(self::PATH)) {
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

    private function isProjectSkillRequest(Request $request): bool
    {
        return in_array($request->method(), ['POST', 'PUT'], true)
            && preg_match('/\Aapi\/v1\/projects\/[^\/]+\/skills(?:\/[^\/]+)?\z/D', $request->path()) === 1;
    }
}
