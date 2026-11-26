<?php

declare(strict_types=1);

use App\Http\Requests\v1\Company\GetCompanyRequest;
use App\Http\Requests\v1\Company\IndexCompanyRequest;
use App\Http\Requests\v1\Company\StoreCompanyRequest;
use App\Http\Requests\v1\Company\UpdateCompanyRequest;
use App\Http\Requests\v1\CompanyInvitation\DeleteCompanyInvitationRequest;
use App\Http\Requests\v1\CompanyInvitation\IndexCompanyInvitationRequest;
use App\Http\Requests\v1\CompanyInvitation\ResendCompanyInvitationRequest;
use App\Http\Requests\v1\CompanyInvitation\StoreCompanyInvitationRequest;
use App\Http\Requests\v1\CompanyMember\DeleteCompanyMemberRequest;
use App\Http\Requests\v1\CompanyMember\IndexCompanyMemberRequest;
use App\Http\Requests\v1\CompanyMember\UpdateCompanyMemberRequest;
use App\Http\Requests\v1\Invitation\AcceptInvitationRequest;
use App\Http\Requests\v1\Project\GetProjectRequest;
use App\Http\Requests\v1\Project\IndexProjectRequest;
use App\Http\Requests\v1\Project\StoreProjectRequest;
use App\Http\Requests\v1\Project\UpdateProjectRequest;
use App\Http\Requests\v1\ProjectMember\DeleteProjectMemberRequest;
use App\Http\Requests\v1\ProjectMember\IndexProjectMemberRequest;
use App\Http\Requests\v1\ProjectMember\UpdateProjectMemberRequest;
use App\Http\Requests\v1\User\GetUserRequest;
use App\Http\Requests\v1\User\IndexUserRequest;
use App\Http\Requests\v1\User\UpdatePlatformRoleUserRequest;

it('denies administrative form requests without a human user', function (string $requestClass): void {
    $request = new $requestClass;
    $request->setUserResolver(static fn (): null => null);

    expect($request->authorize())->toBeFalse();
})->with([
    GetCompanyRequest::class,
    IndexCompanyRequest::class,
    StoreCompanyRequest::class,
    UpdateCompanyRequest::class,
    DeleteCompanyInvitationRequest::class,
    IndexCompanyInvitationRequest::class,
    ResendCompanyInvitationRequest::class,
    StoreCompanyInvitationRequest::class,
    DeleteCompanyMemberRequest::class,
    IndexCompanyMemberRequest::class,
    UpdateCompanyMemberRequest::class,
    AcceptInvitationRequest::class,
    GetProjectRequest::class,
    IndexProjectRequest::class,
    StoreProjectRequest::class,
    UpdateProjectRequest::class,
    DeleteProjectMemberRequest::class,
    IndexProjectMemberRequest::class,
    UpdateProjectMemberRequest::class,
    GetUserRequest::class,
    IndexUserRequest::class,
    UpdatePlatformRoleUserRequest::class,
]);
