<?php

declare(strict_types=1);

use App\Exceptions\CronApiException;
use App\Services\ChatCron\CronServiceSignature;
use Carbon\CarbonImmutable;
use Illuminate\Testing\TestResponse;
use Tests\Support\CronServiceRequest;
use Tests\Support\CronServiceRequestSigner;
use Tests\Support\CronServiceTestFixtures;

beforeEach(function (): void {
    config(['envai.crons.service_secret' => CronServiceTestFixtures::SECRET]);
});

function internalCronCall(object $test, string $body, ?string $secret = null, ?CarbonImmutable $at = null, array $overrides = []): TestResponse
{
    return CronServiceRequest::callRaw(
        $test,
        CronServiceSignature::AUDIENCE_CONTROL_PLANE,
        'POST',
        '/internal/v1/crons/tool',
        $body,
        $secret,
        $at,
        $overrides,
    );
}

describe('cron service internal authentication', function (): void {
    it('rejects every internal call when the service secret is blank', function (): void {
        config(['envai.crons.service_secret' => null]);

        internalCronCall($this, '{}', CronServiceTestFixtures::SECRET)
            ->assertStatus(503)
            ->assertJsonPath('error.type', 'cron_service_unavailable');
    });

    it('rejects a secret shorter than 32 bytes', function (): void {
        config(['envai.crons.service_secret' => 'short-secret']);

        $this->postJson('/internal/v1/crons/tool', [])
            ->assertStatus(503)
            ->assertJsonPath('error.type', 'cron_service_unavailable');
    });

    it('rejects missing and malformed signature headers', function (): void {
        $this->postJson('/internal/v1/crons/tool', [])
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'invalid_cron_signature')
            ->assertJsonPath('error.code', 'invalid_cron_signature')
            ->assertJsonPath('error.message', 'The cron request could not be completed.');

        $invalidSignature = internalCronCall(
            $this,
            '{"prompt":"private cron prompt"}',
            null,
            null,
            [CronServiceSignature::HEADER_SIGNATURE => 'not-hex'],
        );

        $invalidSignature
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'invalid_cron_signature')
            ->assertJsonPath('error.code', 'invalid_cron_signature')
            ->assertJsonPath('error.message', 'The cron request could not be completed.')
            ->assertJsonStructure(['error' => ['type', 'code', 'message']])
            ->assertDontSee(CronServiceTestFixtures::SECRET)
            ->assertDontSee('private cron prompt');

        internalCronCall($this, '{}', null, null, [CronServiceSignature::HEADER_NONCE => 'zz'])
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'invalid_cron_signature');
    });

    it('rejects a tampered body, method, path and audience', function (): void {
        $path = '/internal/v1/crons/tool';
        $body = '{"probe":true}';

        $otherBodySignature = CronServiceRequestSigner::headers('control-plane', 'POST', $path, '{"other":true}');
        internalCronCall($this, $body, null, null, [CronServiceSignature::HEADER_SIGNATURE => $otherBodySignature[CronServiceSignature::HEADER_SIGNATURE]])
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'invalid_cron_signature');

        $otherMethodSignature = CronServiceRequestSigner::headers('control-plane', 'PUT', $path, $body);
        internalCronCall($this, $body, null, null, [CronServiceSignature::HEADER_SIGNATURE => $otherMethodSignature[CronServiceSignature::HEADER_SIGNATURE]])
            ->assertStatus(401);

        $otherPathHeaders = CronServiceRequestSigner::headers('control-plane', 'POST', '/internal/v1/crons/occurrences/occ_01j5abcdefghjkmnpqrstvwxyz/resolve', $body);
        internalCronCall($this, $body, null, null, [
            CronServiceSignature::HEADER_SIGNATURE => $otherPathHeaders[CronServiceSignature::HEADER_SIGNATURE],
        ])->assertStatus(401);

        $executionHeaders = CronServiceRequestSigner::headers(CronServiceSignature::AUDIENCE_EXECUTION_PLANE, 'POST', $path, $body);
        internalCronCall($this, $body, null, null, [
            CronServiceSignature::HEADER_AUDIENCE => $executionHeaders[CronServiceSignature::HEADER_AUDIENCE],
            CronServiceSignature::HEADER_SIGNATURE => $executionHeaders[CronServiceSignature::HEADER_SIGNATURE],
        ])->assertStatus(401);
    });

    it('rejects a timestamp outside the sixty second window', function (): void {
        $at = CarbonImmutable::now()->subSeconds(61);

        internalCronCall($this, '{"probe":true}', null, $at)
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'invalid_cron_signature');
    });

    it('consumes a nonce only once', function (): void {
        $body = '{"probe":true}';
        $headers = CronServiceRequestSigner::headers('control-plane', 'POST', '/internal/v1/crons/tool', $body);

        $replay = function () use ($body, $headers): TestResponse {
            return internalCronCall($this, $body, null, null, $headers);
        };

        $replay()->assertStatus(422);

        $replay()
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'cron_replay_detected');
    });

    it('rejects a signed request carrying a query string', function (): void {
        $body = '{"probe":true}';

        CronServiceRequest::callRaw(
            $this,
            CronServiceSignature::AUDIENCE_CONTROL_PLANE,
            'POST',
            '/internal/v1/crons/tool?extra=1',
            $body,
        )
            ->assertStatus(400)
            ->assertJsonPath('error.type', 'invalid_cron_request');
    });

    it('rejects a body larger than the limit', function (): void {
        $body = '{"blob":"'.str_repeat('a', 131072).'"}';

        internalCronCall($this, $body)
            ->assertStatus(413)
            ->assertJsonPath('error.type', 'payload_too_large');
    });

    it('lets a valid signature reach validation with a safe JSON error', function (): void {
        $response = internalCronCall($this, '{}');

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.message', 'The given data was invalid.')
            ->assertJsonStructure(['error' => ['type', 'message', 'details']]);
    });

    it('verifies every shared signature vector', function (): void {
        $document = CronServiceTestFixtures::document();
        $signature = new CronServiceSignature($document['secret']);

        foreach ($document['vectors'] as $vector) {
            expect($signature->signature(
                (string) $vector['audience'],
                (string) $vector['timestamp'],
                (string) $vector['nonce'],
                (string) $vector['method'],
                (string) $vector['path'],
                (string) $vector['body'],
            ))->toBe($vector['signature']);
        }
    });

    it('accepts a shared vector once and then rejects its replay', function (): void {
        $document = CronServiceTestFixtures::document();
        $vector = $document['vectors'][0];
        $signature = new CronServiceSignature($document['secret']);
        $at = CarbonImmutable::createFromTimestampUTC((int) $vector['timestamp']);

        $signature->verify(
            (string) $vector['audience'],
            (string) $vector['method'],
            (string) $vector['path'],
            (string) $vector['body'],
            (string) $vector['audience'],
            (string) $vector['timestamp'],
            (string) $vector['nonce'],
            (string) $vector['signature'],
            $at,
        );

        expect(fn () => $signature->verify(
            (string) $vector['audience'],
            (string) $vector['method'],
            (string) $vector['path'],
            (string) $vector['body'],
            (string) $vector['audience'],
            (string) $vector['timestamp'],
            (string) $vector['nonce'],
            (string) $vector['signature'],
            $at,
        ))->toThrow(CronApiException::class, 'cron_replay_detected');
    });
});
