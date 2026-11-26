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
use App\Models\User;
use Illuminate\Auth\GenericUser;
use Illuminate\Contracts\Auth\Authenticatable;
use Illuminate\Routing\Route;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Gate;

it('rejects non-human principals before administrative lookups and gates', function (string $requestClass): void {
    $auth = $this->app['auth'];
    $auth->shouldUse('web');
    $auth->guard('web')->logout();

    expect(Auth::user())->toBeNull();

    Gate::shouldReceive('allows')->never();

    $principals = [
        'missing principal' => null,
        'authenticatable non-user principal' => new GenericUser(['id' => 'project-key']),
    ];

    foreach ($principals as $principal) {
        $resolvedPrincipal = null;
        $request = new $requestClass;
        $request->setUserResolver(static function () use ($principal, &$resolvedPrincipal): ?Authenticatable {
            $resolvedPrincipal = $principal;

            return $principal;
        });

        $route = new Route('GET', '/{company}/{project}/{user}/{invitation}', static fn () => null);
        $route->parameters = [];

        foreach ([
            'company' => 'cmp_scope_probe',
            'project' => 'prj_scope_probe',
            'user' => 'usr_scope_probe',
            'invitation' => 'inv_scope_probe',
        ] as $parameter => $value) {
            $route->setParameter($parameter, $value);
        }

        $request->setRouteResolver(static fn (): Route => $route);

        $connection = DB::connection();
        $connection->flushQueryLog();
        $connection->enableQueryLog();

        try {
            $authorized = $request->authorize();
            $queries = $connection->getQueryLog();
        } finally {
            $connection->disableQueryLog();
        }

        expect($authorized)->toBeFalse();
        expect($resolvedPrincipal)->toBe($principal);
        expect($queries)->toBeEmpty();
        expect(Auth::user())->toBeNull();

        if ($principal !== null) {
            expect($principal)->toBeInstanceOf(Authenticatable::class);
            expect($principal)->not->toBeInstanceOf(User::class);
        }
    }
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
