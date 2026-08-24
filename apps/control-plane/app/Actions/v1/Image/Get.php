<?php

declare(strict_types=1);

namespace App\Actions\v1\Image;

use App\Http\Resources\v1\Image\ImageGenerationStatusResource;
use App\Models\ImageGenerationRequestRecord;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Http\Request;
use Lorisleiva\Actions\Concerns\AsAction;

final class Get
{
    use AsAction;

    public function handle(ImageGenerationRequestRecord $record): ImageGenerationRequestRecord
    {
        return $record;
    }

    public function asController(Request $request): ImageGenerationStatusResource
    {
        $user = $request->user();
        if ($user === null) {
            throw new AuthenticationException;
        }

        $id = $request->route('record');
        \assert(is_string($id));

        $record = ImageGenerationRequestRecord::query()
            ->whereKey($id)
            ->where('user_id', $user->getAuthIdentifier())
            ->firstOrFail();

        return new ImageGenerationStatusResource($this->handle($record));
    }
}
