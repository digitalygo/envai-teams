<?php

declare(strict_types=1);

use App\Services\FakeFilesystem\Exceptions\FakeFilesystemException;
use Tests\TestCase;

pest()->extend(TestCase::class);

function expectFakeFilesystemFailure(callable $callback): FakeFilesystemException
{
    try {
        $callback();
    } catch (FakeFilesystemException $e) {
        return $e;
    }

    throw new RuntimeException('Expected a FakeFilesystemException to be thrown.');
}

function validPngBase64(): string
{
    return 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg==';
}

function validJpegBase64(): string
{
    $img = imagecreatetruecolor(1, 1);
    imagefill($img, 0, 0, imagecolorallocate($img, 255, 0, 0));
    ob_start();
    imagejpeg($img);
    $binary = ob_get_clean();
    imagedestroy($img);

    return base64_encode((string) $binary);
}

function validGifBase64(): string
{
    $img = imagecreatetruecolor(1, 1);
    imagefill($img, 0, 0, imagecolorallocate($img, 0, 255, 0));
    ob_start();
    imagegif($img);
    $binary = ob_get_clean();
    imagedestroy($img);

    return base64_encode((string) $binary);
}
