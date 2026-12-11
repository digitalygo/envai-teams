<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\User;

use App\Models\User;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class GetUserRequest extends FormRequest
{
    public function authorize(): bool
    {
        $actor = $this->user();

        if (! $actor instanceof User || ! Gate::allows('viewAny', User::class)) {
            return false;
        }

        $target = User::query()->whereKey((string) $this->route('user'))->firstOrFail();

        return Gate::allows('view', $target);
    }

    public function rules(): array
    {
        return [];
    }
}
