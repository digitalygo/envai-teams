<?php

declare(strict_types=1);

namespace Tests\Support;

use Aws\Command;
use Aws\Exception\AwsException;
use GuzzleHttp\Psr7\Response;
use GuzzleHttp\Psr7\Utils;

final class VersionedObjectDisk
{
    public array $calls = [];

    public array $keys = [];

    public array $versionResponses = [];

    public ?int $versionsFailure = null;

    public string $content = 'text';

    public string $version = 'long-version-identifier';

    public bool $deleted = false;

    public bool $checksumHeader = true;

    public ?int $putFailure = null;

    public ?int $headFailure = null;

    public ?int $getFailure = null;

    public ?int $deleteFailure = null;

    public ?\Closure $duringGet = null;

    public function getClient(): self
    {
        return $this;
    }

    public function allFiles(string $prefix): array
    {
        return array_values(array_filter($this->keys, fn (string $key): bool => str_starts_with($key, $prefix.'/')));
    }

    public function putObject(array $arguments): array
    {
        $this->calls[] = ['put', $arguments];
        if ($this->putFailure !== null) {
            throw $this->failure($this->putFailure);
        }
        $this->content = stream_get_contents($arguments['Body']);

        return ['VersionId' => $this->version];
    }

    public function headObject(array $arguments): array
    {
        $this->calls[] = ['head', $arguments];
        if ($this->headFailure !== null || $this->deleted) {
            throw $this->failure($this->headFailure ?? 404);
        }

        return ['ContentLength' => strlen($this->content), 'Metadata' => ['sha256' => hash('sha256', $this->content)], 'VersionId' => $this->version] + ($this->checksumHeader ? ['ChecksumSHA256' => base64_encode(hash('sha256', $this->content, true))] : []);
    }

    public function getObject(array $arguments): array
    {
        $this->calls[] = ['get', $arguments];
        if ($this->getFailure !== null) {
            throw $this->failure($this->getFailure);
        }
        if ($this->duringGet !== null) {
            ($this->duringGet)();
        }

        return ['Body' => Utils::streamFor($this->content)];
    }

    public function listObjectVersions(array $arguments): array
    {
        $this->calls[] = ['list_versions', $arguments];
        if ($this->versionsFailure !== null) {
            throw $this->failure($this->versionsFailure);
        }

        return array_shift($this->versionResponses) ?? ['Versions' => [], 'DeleteMarkers' => [], 'IsTruncated' => false];
    }

    public function deleteObject(array $arguments): array
    {
        $this->calls[] = ['delete', $arguments];
        if ($this->deleteFailure !== null) {
            throw $this->failure($this->deleteFailure);
        }
        $this->deleted = true;

        return [];
    }

    private function failure(int $status): AwsException
    {
        return new AwsException('storage failure', new Command('Test'), ['response' => new Response($status)]);
    }
}
