<?php

declare(strict_types=1);

namespace App\Actions\v1\Image;

use App\Http\Requests\v1\Image\UploadRequest;
use App\Http\Resources\v1\Image\ImageUploadResource;
use App\Models\ImageUploadRecord;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Storage;
use Lorisleiva\Actions\Concerns\AsAction;

final class Upload
{
    use AsAction;

    public function handle(UploadedFile $file): ImageUploadRecord
    {
        $disk = 'local';
        $filename = $file->hashName();
        $path = "uploads/{$filename}";

        Storage::disk($disk)->putFileAs('uploads', $file, $filename);

        return ImageUploadRecord::query()->create([
            'disk' => $disk,
            'file_path' => $path,
            'mime_type' => $file->getMimeType(),
            'size' => $file->getSize(),
            'original_filename' => $file->getClientOriginalName(),
            'expires_at' => now()->addDay(),
        ]);
    }

    public function asController(UploadRequest $request): ImageUploadResource
    {
        $file = $request->file('file');
        assert($file instanceof UploadedFile);

        $record = $this->handle($file);

        return new ImageUploadResource($record);
    }
}
