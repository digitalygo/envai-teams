<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

final class ConversionCostEvidence
{
    public function evidence(string $provider, string $providerAccount, array $usage, ?string $resolvedModel, ?array $tariff): array
    {
        $unit = $provider === 'mistral' ? 'pages_processed' : 'audio_duration_secs';
        $unknown = ['provenance' => 'unknown', 'amount' => null, 'currency' => null, 'units' => $usage, 'reason' => 'applicable_tariff_unavailable'];
        if (! isset($usage[$unit]) || ! is_numeric($usage[$unit])) {
            return [...$unknown, 'reason' => 'provider_units_unavailable'];
        }
        $tariffModel = $resolvedModel ?? ($provider === 'elevenlabs' ? ElevenLabsProvider::LEGACY_MODEL : null);
        if ($tariff === null || ! function_exists('bcmul') || ($tariff['provider_account'] ?? null) !== $providerAccount || ($tariff['model'] ?? null) !== $tariffModel || ($tariff['unit'] ?? null) !== $unit || empty($tariff['id']) || empty($tariff['version']) || preg_match('/^[A-Z]{3}$/D', $tariff['currency'] ?? '') !== 1) {
            return $unknown;
        }
        foreach (['unit_price', 'minimum_units', 'rounding_step'] as $field) {
            if (! is_string($tariff[$field] ?? null) || preg_match('/^(0|[1-9][0-9]*)(\.[0-9]{1,12})?$/D', $tariff[$field]) !== 1) {
                return [...$unknown, 'reason' => 'invalid_tariff_configuration'];
            }
        }
        $denominator = $tariff['price_unit_denominator'] ?? null;
        if ($denominator !== null && (! is_string($denominator) || preg_match('/^(0|[1-9][0-9]*)(\.[0-9]{1,12})?$/D', $denominator) !== 1 || bccomp($denominator, '0', 12) <= 0)) {
            return [...$unknown, 'reason' => 'invalid_tariff_configuration'];
        }
        $denominator = (string) ($denominator ?? '1');
        $actual = (string) $usage[$unit];
        if (preg_match('/^(0|[1-9][0-9]*)(\.[0-9]{1,12})?$/D', $actual) !== 1 || bccomp($tariff['rounding_step'], '0', 12) <= 0) {
            return [...$unknown, 'reason' => 'invalid_tariff_units'];
        }
        $billable = bccomp($actual, $tariff['minimum_units'], 12) < 0 ? $tariff['minimum_units'] : $actual;
        $blocks = bcdiv($billable, $tariff['rounding_step'], 0);
        if (bccomp(bcmul($blocks, $tariff['rounding_step'], 12), $billable, 12) < 0) {
            $blocks = bcadd($blocks, '1', 0);
        }
        $billable = bcmul($blocks, $tariff['rounding_step'], 12);

        return ['provenance' => 'tariff_calculated', 'currency' => $tariff['currency'], 'amount' => bcdiv(bcmul($billable, $tariff['unit_price'], 24), $denominator, 12), 'tariff_id' => $tariff['id'], 'tariff_version' => $tariff['version'], 'units' => $usage, 'formula' => ['unit' => $unit, 'actual_units' => $actual, 'billable_units' => $billable, 'unit_price' => $tariff['unit_price'], 'price_unit_denominator' => $denominator, 'minimum_units' => $tariff['minimum_units'], 'rounding_step' => $tariff['rounding_step'], 'precision' => 12]];
    }
}
