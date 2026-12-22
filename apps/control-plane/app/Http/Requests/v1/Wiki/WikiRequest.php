<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Wiki;

use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;
use App\Services\Wiki\WikiMode;
use Illuminate\Foundation\Http\FormRequest;

abstract class WikiRequest extends FormRequest
{
    public function authorize(): bool
    {
        $workspace = $this->route('workspace');
        $context = app(ProjectContext::class);

        return $this->surfaceAllowed()
            && $workspace instanceof Workspace
            && $context->isResolved()
            && $context->projectIdOrNull() === $workspace->project_id;
    }

    protected function surfaceAllowed(): bool
    {
        return WikiMode::managed();
    }

    protected function prepareForValidation(): void
    {
        $this->merge(['idempotency_key' => $this->header('Idempotency-Key')]);
    }
}
