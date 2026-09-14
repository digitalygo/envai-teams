<?php

declare(strict_types=1);

use App\Exceptions\MediaPipelineException;

it('exposes two static generic failures without a chained cause', function (): void {
    $unexpected = MediaPipelineException::unexpected();
    $retryable = MediaPipelineException::retryable();

    expect($unexpected->getMessage())->toBe('The media generation pipeline failed.');
    expect($unexpected->getPrevious())->toBeNull();
    expect($retryable->getMessage())->toBe('The media generation pipeline is temporarily unavailable.');
    expect($retryable->getPrevious())->toBeNull();
});
