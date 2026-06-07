<?php

declare(strict_types=1);

namespace App\Services\AI;

use App\Services\AI\Base\AbstractModelDriver;
use Illuminate\Contracts\Foundation\Application;

final readonly class ModelCatalogService
{
    public function __construct(
        private ProviderRegistry $registry,
        private Application $app,
    ) {}

    /**
     * @return array<int, array{model: string, providers: array<int, string>, price_classes: array<int, array{key: string, label: string, providers_count: int, average_price: array{amount: string|null, currency: string|null}}>, model_settings: array<int, array{key: string, type: string, providers: array<int, string>, default: mixed, enum: array<int, string>|null, range: array<int, int>|null, defaults_by_provider: array<string, mixed>|null}>}>
     */
    public function catalog(): array
    {
        $this->registry->boot();

        $modelMap = $this->registry->getModelMap();

        $grouped = [];

        foreach ($modelMap as $concreteCode => $entry) {
            /** @var class-string<AbstractModelDriver> $modelClass */
            $modelClass = $entry['modelClass'];
            $providerKey = $entry['provider'];

            if (! $modelClass::isPubliclyAvailable()) {
                continue;
            }

            $canonical = $modelClass::canonicalModel();

            if (! isset($grouped[$canonical])) {
                $grouped[$canonical] = [
                    'model' => $canonical,
                    'providers' => [],
                    'price_classes' => [],
                    '_entries' => [],
                    '_labels' => [],
                    '_modelSettingsRaw' => [],
                ];
            }

            if (! in_array($providerKey, $grouped[$canonical]['providers'], true)) {
                $grouped[$canonical]['providers'][] = $providerKey;
            }

            $pricingSchema = $modelClass::catalogPricingSchema();
            $requiredFields = $this->resolveRequiredFields($modelClass);

            $priceClassMap = [];
            if ($pricingSchema !== []) {
                foreach ($pricingSchema as $pcKey => $pc) {
                    if (! isset($grouped[$canonical]['_labels'][$pcKey])) {
                        $grouped[$canonical]['_labels'][$pcKey] = $pc['label'];
                    }
                    if (! isset($priceClassMap[$pcKey])) {
                        $priceClassMap[$pcKey] = [];
                    }
                    $priceClassMap[$pcKey][] = [
                        'provider' => $providerKey,
                        'concrete_model' => $concreteCode,
                        'required_fields' => $requiredFields,
                        'price' => [
                            'amount' => $pc['amount_micros'] !== null
                                ? number_format($pc['amount_micros'] / 1_000_000, 6, '.', '')
                                : null,
                            'currency' => $pc['currency'],
                            'source' => $pc['source'],
                        ],
                    ];
                }
            } else {
                $priceClassMap['unknown'] = [
                    [
                        'provider' => $providerKey,
                        'concrete_model' => $concreteCode,
                        'required_fields' => $requiredFields,
                        'price' => [
                            'amount' => null,
                            'currency' => null,
                            'source' => null,
                        ],
                    ],
                ];
            }

            foreach ($priceClassMap as $pcKey => $entries) {
                $grouped[$canonical]['_entries'][$pcKey] = array_merge(
                    $grouped[$canonical]['_entries'][$pcKey] ?? [],
                    $entries,
                );
            }

            $modelSettings = $this->resolveModelSettingsSchema($modelClass);
            if ($modelSettings !== []) {
                $grouped[$canonical]['_modelSettingsRaw'][] = [
                    'provider' => $providerKey,
                    'concrete_model' => $concreteCode,
                    'schema' => $modelSettings,
                ];
            }
        }

        $result = [];

        ksort($grouped, SORT_NATURAL);

        foreach ($grouped as $canonical => $data) {
            sort($data['providers']);
            ksort($data['_entries'], SORT_NATURAL);
            $priceClasses = [];

            foreach ($data['_entries'] as $pcKey => $entries) {
                $schema = $this->firstSchemaForClass($data, $pcKey);

                $providerAmounts = [];
                foreach ($entries as $entry) {
                    $amount = $entry['price']['amount'] !== null ? (float) $entry['price']['amount'] : null;
                    if ($amount !== null) {
                        $providerAmounts[$entry['provider']][] = $amount;
                    }
                }

                $providerAverages = array_map(
                    fn (array $amounts): float => array_sum($amounts) / count($amounts),
                    $providerAmounts,
                );

                $providerCount = count($providerAverages);

                $averageAmount = $providerAverages !== []
                    ? number_format(array_sum($providerAverages) / $providerCount, 6, '.', '')
                    : null;

                $priceClasses[] = [
                    'key' => $pcKey,
                    'label' => $schema['label'] ?? $pcKey,
                    'providers_count' => $providerCount,
                    'average_price' => [
                        'amount' => $averageAmount,
                        'currency' => $averageAmount !== null ? ($entries[0]['price']['currency'] ?? null) : null,
                    ],
                ];
            }

            $result[] = [
                'model' => $data['model'],
                'providers' => array_values($data['providers']),
                'price_classes' => $priceClasses,
                'model_settings' => $this->buildModelSettings($data['_modelSettingsRaw']),
            ];
        }

        return $result;
    }

    /**
     * @param  class-string<AbstractModelDriver>  $modelClass
     * @return array<int, string>
     */
    private function resolveRequiredFields(string $modelClass): array
    {
        try {
            /** @var AbstractModelDriver $driver */
            $driver = $this->app->make($modelClass);

            return $driver->requiredFields();
        } catch (\Throwable) {
            return [];
        }
    }

    /**
     * @param  array{_entries: array<string, array<int, array{price: array{amount: string|null, currency: string|null, source: string|null}}>>, _labels?: array<string, string>}  $data
     * @return array{label: string}|null
     */
    private function firstSchemaForClass(array $data, string $pcKey): ?array
    {
        $entries = $data['_entries'][$pcKey] ?? [];

        if ($entries === []) {
            return null;
        }

        $label = $data['_labels'][$pcKey] ?? $pcKey;

        return ['label' => $label];
    }

    /**
     * @param  class-string<AbstractModelDriver>  $modelClass
     * @return array<string, array{type: string, default: mixed, required?: bool, enum?: array<int, string>, range?: array<int, int>}>
     */
    private function resolveModelSettingsSchema(string $modelClass): array
    {
        try {
            /** @var AbstractModelDriver $driver */
            $driver = $this->app->make($modelClass);

            return $driver->modelSettingsSchema();
        } catch (\Throwable) {
            return [];
        }
    }

    /**
     * @param  array<int, array{provider: string, concrete_model: string, schema: array<string, array{type: string, default: mixed, required?: bool, enum?: array<int, string>, range?: array<int, int>}>}>  $rawEntries
     * @return array<int, array{key: string, type: string, providers: array<int, string>, default: mixed, enum: array<int, string>|null, range: array<int, int>|null, defaults_by_provider: array<string, mixed>|null}>
     */
    private function buildModelSettings(array $rawEntries): array
    {
        if ($rawEntries === []) {
            return [];
        }

        $byKey = [];

        foreach ($rawEntries as $entry) {
            $provider = $entry['provider'];

            foreach ($entry['schema'] as $key => $def) {
                if (! isset($byKey[$key])) {
                    $byKey[$key] = [
                        'types' => [],
                        'providers' => [],
                        'defaults_by_provider' => [],
                        'enums' => [],
                        'ranges' => [],
                        'default' => $def['default'] ?? null,
                    ];
                }

                $byKey[$key]['types'][$def['type'] ?? 'mixed'] = true;

                if (! in_array($provider, $byKey[$key]['providers'], true)) {
                    $byKey[$key]['providers'][] = $provider;
                }

                if (array_key_exists('default', $def)) {
                    $byKey[$key]['defaults_by_provider'][$provider] = $def['default'];
                }

                if (isset($def['enum']) && is_array($def['enum'])) {
                    $byKey[$key]['enums'][] = $def['enum'];
                }

                if (isset($def['range']) && is_array($def['range']) && count($def['range']) === 2) {
                    $byKey[$key]['ranges'][] = $def['range'];
                }
            }
        }

        $result = [];

        foreach ($byKey as $key => $aggregated) {
            sort($aggregated['providers']);

            $types = array_keys($aggregated['types']);
            $resolvedType = count($types) === 1 ? $types[0] : 'mixed';

            $resolvedEnum = null;
            if ($aggregated['enums'] !== []) {
                $union = array_unique(array_merge(...$aggregated['enums']));
                sort($union);
                $resolvedEnum = $union;
            }

            $resolvedRange = null;
            if ($aggregated['ranges'] !== []) {
                $unique = array_unique($aggregated['ranges'], SORT_REGULAR);
                if (count($unique) === 1) {
                    $resolvedRange = $unique[array_key_first($unique)];
                }
            }

            $allDefaults = $aggregated['defaults_by_provider'];
            $uniqueDefaults = array_unique($allDefaults, SORT_REGULAR);
            $resolvedDefault = count($uniqueDefaults) === 1
                ? $allDefaults[array_key_first($allDefaults)]
                : null;

            $hasDefaultConflict = count($uniqueDefaults) > 1;

            $result[] = array_filter([
                'key' => $key,
                'type' => $resolvedType,
                'providers' => $aggregated['providers'],
                'default' => $resolvedDefault,
                'enum' => $resolvedEnum,
                'range' => $resolvedRange,
                'defaults_by_provider' => $hasDefaultConflict ? $allDefaults : null,
            ], fn (mixed $v): bool => $v !== null);
        }

        return array_values($result);
    }
}
