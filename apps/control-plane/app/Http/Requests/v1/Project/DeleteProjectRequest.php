<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Project;

use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class DeleteProjectRequest extends FormRequest
{
    public function authorize(): bool
    {
        $user = $this->user();

        if (! $user instanceof User) {
            return false;
        }

        $project = app(TenancyAccess::class)->managedProject($user, (string) $this->route('project'));

        return Gate::allows('delete', $project);
    }

    public function rules(): array
    {
        return [
            'id' => ['prohibited'],
            'name' => ['prohibited'],
            'company_id' => ['prohibited'],
        ];
    }
}
