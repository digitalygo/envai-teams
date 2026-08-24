<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\WorkspaceFile;

use App\Rules\WorkspaceFilePath;

final class IndexWorkspaceFileRequest extends WorkspaceFileRequest
{
    protected function ability(): string
    {
        return 'view';
    }

    /**
     * @return array<string, array<int, mixed>>
     */
    public function rules(): array
    {
        return [
            'path' => ['required', 'string', new WorkspaceFilePath(allowRoot: true)],
        ];
    }
}
