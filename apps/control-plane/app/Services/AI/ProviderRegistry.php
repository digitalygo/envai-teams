<?php

declare(strict_types=1);

namespace App\Services\AI;

use App\Services\AI\Base\AbstractModelDriver;
use App\Services\AI\Base\AbstractProviderDriver;
use App\Services\AI\Data\Internal\ResolvedDriverPairData;
use App\Services\AI\Exceptions\DuplicateModelCodeException;
use App\Services\AI\Exceptions\UnknownModelException;

final class ProviderRegistry
{
    /**
     * @var array<string, AbstractProviderDriver>
     */
    private array $providerInstances = [];

    /**
     * @var array<string, array{provider: string, modelClass: class-string<AbstractModelDriver>}>
     */
    private array $modelMap = [];

    /**
     * @var array<string, list<string>>
     */
    private array $canonicalIndex = [];

    private bool $booted = false;

    /**
     * @param  AbstractProviderDriver[]  $providers
     */
    public function __construct(
        private readonly iterable $providers,
    ) {}

    public function boot(): void
    {
        if ($this->booted) {
            return;
        }

        foreach ($this->providers as $provider) {
            $this->providerInstances[$provider->key()] = $provider;

            foreach ($provider->models() as $modelCode => $modelDriverClass) {
                if (isset($this->modelMap[$modelCode])) {
                    $existing = $this->modelMap[$modelCode];
                    throw new DuplicateModelCodeException(
                        $modelCode,
                        $existing['provider'],
                        $provider->key(),
                    );
                }

                $this->modelMap[$modelCode] = [
                    'provider' => $provider->key(),
                    'modelClass' => $modelDriverClass,
                ];

                $canonical = $modelDriverClass::canonicalModel();
                $this->canonicalIndex[$canonical][] = $modelCode;
            }
        }

        $this->booted = true;
    }

    /**
     * @return array<string, AbstractProviderDriver>
     */
    public function all(): array
    {
        return $this->providerInstances;
    }

    public function provider(string $key): AbstractProviderDriver
    {
        if (! isset($this->providerInstances[$key])) {
            throw new UnknownModelException($key);
        }

        return $this->providerInstances[$key];
    }

    /**
     * @return list<string>
     */
    public function getCandidates(string $canonicalModel): array
    {
        $this->boot();

        if (! isset($this->canonicalIndex[$canonicalModel])) {
            throw new UnknownModelException($canonicalModel);
        }

        return $this->canonicalIndex[$canonicalModel];
    }

    public function resolveConcrete(string $model): ResolvedDriverPairData
    {
        $this->boot();

        if (! isset($this->modelMap[$model])) {
            throw new UnknownModelException($model);
        }

        $entry = $this->modelMap[$model];
        $providerKey = $entry['provider'];
        $modelClass = $entry['modelClass'];

        $providerDriver = $this->providerInstances[$providerKey];
        $modelDriver = app($modelClass);

        return new ResolvedDriverPairData($providerDriver, $modelDriver);
    }

    /** @deprecated Use resolveConcrete() for concrete codes or resolve via ImageRouter */
    public function resolveModel(string $model): ResolvedDriverPairData
    {
        return $this->resolveConcrete($model);
    }

    public function assertUniqueModelCodes(): void
    {
        $this->boot();
    }

    /**
     * @return array<string, array{provider: string, modelClass: class-string<AbstractModelDriver>}>
     */
    public function getModelMap(): array
    {
        $this->boot();

        return $this->modelMap;
    }

    /**
     * @return array<string, list<string>>
     */
    public function getCanonicalIndex(): array
    {
        $this->boot();

        return $this->canonicalIndex;
    }
}
