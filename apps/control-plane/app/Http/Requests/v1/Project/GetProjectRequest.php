<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Project;

use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class GetProjectRequest extends FormRequest
{
    public function authorize(): bool
    {
        $user = $this->user();

        if (! $user instanceof User) {
            return false;
        }

        $project = app(TenancyAccess::class)->visibleProject($user, (string) $this->route('project'));

        return Gate::allows('view', $project);
    }

    public function rules(): array
    {
        return [];
    }
}
