<?php

declare(strict_types=1);

use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Providers\Replicate\ReplicateProviderDriver;
use Illuminate\Http\Request;

describe('Replicate webhook verification', function (): void {
    beforeEach(function (): void {
        config()->set('services.replicate.webhook_secret', null);
        app()->detectEnvironment(fn () => 'testing');
        $this->driver = app(ReplicateProviderDriver::class);
    });

    it('passes when webhook secret is not configured in testing env', function (): void {
        config()->set('services.replicate.webhook_secret', null);
        app()->detectEnvironment(fn () => 'testing');
        $request = Request::create('/webhook', 'POST', [], [], [], [], '{}');

        expect(fn () => $this->driver->verifyWebhook($request))
            ->not->toThrow(Throwable::class);
    });

    it('passes when webhook secret is empty string in testing env', function (): void {
        config()->set('services.replicate.webhook_secret', '');
        app()->detectEnvironment(fn () => 'testing');
        $request = Request::create('/webhook', 'POST', [], [], [], [], '{}');

        expect(fn () => $this->driver->verifyWebhook($request))
            ->not->toThrow(Throwable::class);
    });

    it('throws when webhook secret is not configured outside testing', function (): void {
        config()->set('services.replicate.webhook_secret', null);
        app()->detectEnvironment(fn () => 'production');
        $request = Request::create('/webhook', 'POST', [], [], [], [], '{}');

        expect(fn () => $this->driver->verifyWebhook($request))
            ->toThrow(ProviderResponseException::class, 'Webhook secret not configured.');
    });

    it('throws when required headers are missing', function (): void {
        config()->set('services.replicate.webhook_secret', 'whsec_abc123');
        $request = Request::create('/webhook', 'POST', [], [], [], [], '{}');

        expect(fn () => $this->driver->verifyWebhook($request))
            ->toThrow(ProviderResponseException::class, 'Missing Replicate webhook signature headers.');
    });

    it('throws when signature is invalid', function (): void {
        $secretBase64 = base64_encode('test-secret-key-material');
        config()->set('services.replicate.webhook_secret', 'whsec_'.$secretBase64);

        $request = Request::create('/webhook', 'POST', [], [], [], [
            'HTTP_webhook-id' => 'msg_123',
            'HTTP_webhook-timestamp' => (string) time(),
            'HTTP_webhook-signature' => 'v1,bad_signature_here',
        ], '{"body":"test"}');

        expect(fn () => $this->driver->verifyWebhook($request))
            ->toThrow(ProviderResponseException::class, 'Invalid Replicate webhook signature.');
    });

    it('accepts valid signature with correct HMAC', function (): void {
        $secretKey = 'test-secret-key-material';
        $secretBase64 = base64_encode($secretKey);
        config()->set('services.replicate.webhook_secret', 'whsec_'.$secretBase64);

        $webhookId = 'msg_123';
        $webhookTimestamp = (string) time();
        $body = '{"output":"result"}';

        $signedContent = "{$webhookId}.{$webhookTimestamp}.{$body}";
        $expectedSignature = base64_encode(
            hash_hmac('sha256', $signedContent, $secretKey, true),
        );

        $request = Request::create('/webhook', 'POST', [], [], [], [
            'HTTP_webhook-id' => $webhookId,
            'HTTP_webhook-timestamp' => $webhookTimestamp,
            'HTTP_webhook-signature' => "v1,{$expectedSignature}",
        ], $body);

        expect(fn () => $this->driver->verifyWebhook($request))
            ->not->toThrow(Throwable::class);
    });

    it('accepts valid signature from multiple signatures', function (): void {
        $secretKey = 'test-secret-key-material';
        $secretBase64 = base64_encode($secretKey);
        config()->set('services.replicate.webhook_secret', 'whsec_'.$secretBase64);

        $webhookId = 'msg_456';
        $webhookTimestamp = (string) time();
        $body = '{"output":"result"}';

        $signedContent = "{$webhookId}.{$webhookTimestamp}.{$body}";
        $expectedSignature = base64_encode(
            hash_hmac('sha256', $signedContent, $secretKey, true),
        );

        $signatures = "v1,bad_signature v1,{$expectedSignature}";

        $request = Request::create('/webhook', 'POST', [], [], [], [
            'HTTP_webhook-id' => $webhookId,
            'HTTP_webhook-timestamp' => $webhookTimestamp,
            'HTTP_webhook-signature' => $signatures,
        ], $body);

        expect(fn () => $this->driver->verifyWebhook($request))
            ->not->toThrow(Throwable::class);
    });

    it('throws when webhook timestamp is outside tolerance window', function (): void {
        $secretKey = 'test-secret-key-material';
        $secretBase64 = base64_encode($secretKey);
        config()->set('services.replicate.webhook_secret', 'whsec_'.$secretBase64);

        $webhookId = 'msg_stale';
        $webhookTimestamp = (string) (time() - 600);
        $body = '{"output":"result"}';

        $signedContent = "{$webhookId}.{$webhookTimestamp}.{$body}";
        $expectedSignature = base64_encode(
            hash_hmac('sha256', $signedContent, $secretKey, true),
        );

        $request = Request::create('/webhook', 'POST', [], [], [], [
            'HTTP_webhook-id' => $webhookId,
            'HTTP_webhook-timestamp' => $webhookTimestamp,
            'HTTP_webhook-signature' => "v1,{$expectedSignature}",
        ], $body);

        expect(fn () => $this->driver->verifyWebhook($request))
            ->toThrow(ProviderResponseException::class, 'Replicate webhook timestamp outside tolerance window.');
    });
});
