<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\CompanyInvitation;

use App\Models\CompanyInvitation;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class ResendCompanyInvitationRequest extends FormRequest
{
    public function authorize(): bool
    {
        $user = $this->user();

        if (! $user instanceof User) {
            return false;
        }

        $company = app(TenancyAccess::class)->managedCompany($user, (string) $this->route('company'));
        $invitation = CompanyInvitation::query()
            ->where('company_id', $company->getKey())
            ->whereKey((string) $this->route('invitation'))
            ->first();

        if ($invitation === null) {
            throw new NotFoundHttpException;
        }

        return Gate::allows('resend', [$invitation, $company]);
    }

    public function rules(): array
    {
        return [];
    }
}
