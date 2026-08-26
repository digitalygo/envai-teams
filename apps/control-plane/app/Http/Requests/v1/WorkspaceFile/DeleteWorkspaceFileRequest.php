<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\WorkspaceFile;

use App\Rules\WorkspaceFilePath;
use Illuminate\Validation\Rule;

final class DeleteWorkspaceFileRequest extends WorkspaceFileRequest
{
    protected function ability(): string
    {
        return 'update';
    }

    /**
     * @return array<string, array<int, mixed>>
     */
    public function rules(): array
    {
        return [
            'path' => ['required', 'string', new WorkspaceFilePath],
            'recursive' => ['sometimes', Rule::in([true, false, 'true', 'false', '1', '0', 1, 0])],
        ];
    }
}
