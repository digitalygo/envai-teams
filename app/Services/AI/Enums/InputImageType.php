<?php

declare(strict_types=1);

namespace App\Services\AI\Enums;

enum InputImageType: string
{
    case Url = 'url';
    case Base64 = 'base64';
    case UploadId = 'upload_id';
}
