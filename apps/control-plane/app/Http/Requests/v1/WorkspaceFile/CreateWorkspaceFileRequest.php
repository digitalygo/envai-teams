<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\WorkspaceFile;

use App\Rules\WorkspaceFileContent;
use App\Rules\WorkspaceFilePath;

final class CreateWorkspaceFileRequest extends WorkspaceFileRequest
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
        $path = $this->input('path');

        return [
            'path' => ['required', 'string', new WorkspaceFilePath],
            'content' => ['required', 'string', new WorkspaceFileContent(memoryFile: $path === '/MEMORY.md')],
        ];
    }
}
