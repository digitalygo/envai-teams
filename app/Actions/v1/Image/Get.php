<?php

declare(strict_types=1);

namespace App\Actions\v1\Image;

use App\Http\Resources\v1\Image\ImageGenerationStatusResource;
use App\Models\ImageGenerationRequestRecord;
use Lorisleiva\Actions\Concerns\AsAction;

final class Get
{
    use AsAction;

    public function handle(ImageGenerationRequestRecord $record): ImageGenerationRequestRecord
    {
        return $record;
    }

    public function asController(ImageGenerationRequestRecord $record): ImageGenerationStatusResource
    {
        return new ImageGenerationStatusResource($this->handle($record));
    }
}
