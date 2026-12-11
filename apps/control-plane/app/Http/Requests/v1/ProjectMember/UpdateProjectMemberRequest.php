<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ProjectMember;

use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class UpdateProjectMemberRequest extends FormRequest
{
    public function authorize(): bool
    {
        $user = $this->user();

        if (! $user instanceof User) {
            return false;
        }

        $access = app(TenancyAccess::class);
        $project = $access->managedProject($user, (string) $this->route('project'));
        $membership = $access->companyMember($user, $project->company, (string) $this->route('user'));

        return Gate::allows('assignMember', [$project, $membership]);
    }

    public function rules(): array
    {
        return [
            'id' => ['prohibited'],
            'company_id' => ['prohibited'],
            'project_id' => ['prohibited'],
            'user_id' => ['prohibited'],
            'role' => ['prohibited'],
            'is_super_admin' => ['prohibited'],
            'created_at' => ['prohibited'],
            'updated_at' => ['prohibited'],
        ];
    }
}
