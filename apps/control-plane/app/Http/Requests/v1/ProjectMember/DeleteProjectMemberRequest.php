<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ProjectMember;

use App\Models\ProjectMembership;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class DeleteProjectMemberRequest extends FormRequest
{
    public function authorize(): bool
    {
        $user = $this->user();

        if (! $user instanceof User) {
            return false;
        }

        $project = app(TenancyAccess::class)->managedProject($user, (string) $this->route('project'));
        $membership = ProjectMembership::query()
            ->where('project_id', $project->getKey())
            ->where('user_id', (string) $this->route('user'))
            ->first();

        if ($membership === null) {
            throw new NotFoundHttpException;
        }

        return Gate::allows('removeMember', [$project, $membership]);
    }

    public function rules(): array
    {
        return [];
    }
}
