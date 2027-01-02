<?php

declare(strict_types=1);

use Illuminate\Support\Facades\Route;
use Symfony\Component\Yaml\Yaml;
use Tests\Support\OpenApiContractPath;

function openApiDocument(string $copy): array
{
    return Yaml::parseFile(OpenApiContractPath::resolve($copy));
}

function openApiLocalRefs(mixed $node, array &$refs = []): array
{
    if (is_array($node)) {
        foreach ($node as $key => $value) {
            if ($key === '$ref' && is_string($value) && str_starts_with($value, '#/')) {
                $refs[] = $value;
            }

            openApiLocalRefs($value, $refs);
        }
    }

    return $refs;
}

function openApiResolve(array $document, string $ref): bool
{
    $segments = explode('/', substr($ref, 2));
    $current = $document;

    foreach ($segments as $segment) {
        $segment = str_replace(['~1', '~0'], ['/', '~'], $segment);

        if (! is_array($current) || ! array_key_exists($segment, $current)) {
            return false;
        }

        $current = $current[$segment];
    }

    return true;
}

describe('OpenAPI contract', function (): void {
    it('documents completion numeric page selection in both copies', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);
            $parameters = collect($document['paths']['/workspaces/{workspace_id}/chats/{chat_id}/completions']['get']['parameters']);
            $page = $parameters->firstWhere('name', 'page');
            $perPage = $parameters->firstWhere('name', 'per_page');

            expect($parameters->where('name', 'page'))->toHaveCount(1)
                ->and($page['in'])->toBe('query')
                ->and($page['required'])->toBeFalse()
                ->and($page['schema'])->toBe(['type' => 'integer', 'minimum' => 1, 'default' => 1])
                ->and($perPage['schema'])->toBe(['type' => 'integer', 'minimum' => 1, 'maximum' => 100, 'default' => 15]);
        }
    });

    it('parses both copies and resolves every local reference', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);

            expect($document)->toBeArray();

            $refs = openApiLocalRefs($document);

            expect($refs)->not->toBeEmpty();

            foreach (array_unique($refs) as $ref) {
                expect(openApiResolve($document, $ref))->toBeTrue("Unresolved reference {$ref} in {$copy}");
            }
        }
    });

    it('requires a non-null expiry on generation acceptance and status records', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);

            $accepted = $document['components']['schemas']['ImageGenerationAcceptedRecord'];
            $status = $document['components']['schemas']['ImageGenerationStatusRecord'];

            expect($accepted['required'])->toContain('expires_at');
            expect($accepted['properties']['expires_at']['type'])->toBe('string');

            expect($status['required'])->toContain('expires_at');
            expect($status['properties']['expires_at']['type'])->toBe('string');
        }
    });

    it('keeps the acceptance and status records aligned across copies', function (): void {
        $docs = openApiDocument('docs');
        $contracts = openApiDocument('contracts');

        expect($contracts['components']['schemas']['ImageGenerationAcceptedRecord'])
            ->toEqual($docs['components']['schemas']['ImageGenerationAcceptedRecord']);

        foreach (['ImageGenerationAcceptedRecord', 'ImageGenerationStatusRecord'] as $schema) {
            expect($contracts['components']['schemas'][$schema]['properties']['expires_at'])
                ->toEqual($docs['components']['schemas'][$schema]['properties']['expires_at']);
        }
    });

    it('documents the uniform webhook rate limit', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);

            $responses = $document['paths']['/webhooks/providers/{provider}']['post']['responses'];

            expect($responses)->toHaveKey('429');
            expect($responses['429']['$ref'])->toBe('#/components/responses/TooManyRequestsError');
        }
    });

    it('never exposes internal storage descriptors in the file schema', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);

            $properties = $document['components']['schemas']['ImageGenerationStatusRecord']['properties']['files']['items']['properties'];

            expect(array_keys($properties))->toBe(['artifact_id', 'mime_type', 'size', 'download_url']);
        }
    });

    it('requires both platform model defaults and permits explicit null in both copies', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $schemas = openApiDocument($copy)['components']['schemas'];
            $defaults = $schemas['ModelDefaults'];

            expect($schemas['ModelList']['required'])->toContain('defaults')
                ->and($schemas['ModelList']['properties']['defaults']['$ref'])->toBe('#/components/schemas/ModelDefaults')
                ->and($defaults['type'])->toBe('object')
                ->and($defaults['required'])->toBe(['orchestrator', 'subagent'])
                ->and(array_keys($defaults['properties']))->toBe(['orchestrator', 'subagent']);

            foreach (['orchestrator', 'subagent'] as $role) {
                expect($defaults['properties'][$role]['type'])->toBe(['string', 'null']);
            }
        }

        expect(file_get_contents(OpenApiContractPath::resolve('docs')))
            ->toBe(file_get_contents(OpenApiContractPath::resolve('contracts')));
    });

    it('documents the openrouter model metadata on the combined llm entry', function (): void {
        $document = openApiDocument('contracts');
        $properties = $document['components']['schemas']['LlmModelEntry']['properties'];

        foreach (['display_name', 'description', 'canonical_slug', 'hugging_face_id', 'context_length', 'max_completion_tokens', 'pricing', 'architecture', 'supported_parameters', 'default_parameters', 'reasoning', 'knowledge_cutoff', 'upstream_expiration_date', 'alias_target', 'is_moderated', 'synced_at'] as $property) {
            expect($properties)->toHaveKey($property);
        }

        expect($properties)
            ->not->toHaveKey('upstream_payload_hash')
            ->not->toHaveKey('last_seen_at')
            ->not->toHaveKey('upstream_available');

        $pricing = $document['components']['schemas']['OpenRouterPricing'];

        expect($pricing['additionalProperties']['oneOf'])
            ->toContain(['type' => 'string'])
            ->toContain(['type' => 'object']);
    });

    it('documents the internal reserve response without a budget total', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);
            $schemas = $document['components']['schemas'];
            $reservation = $schemas['InternalBillingReservation'];
            $limits = $schemas['InternalBillingToolLimits'];
            $rates = $schemas['InternalBillingLlmRates'];

            expect($reservation['required'])->not->toContain('tool_limits')
                ->and($reservation['properties']['max_tokens']['minimum'])->toBe(0)
                ->and($reservation['properties']['max_price']['oneOf'][0]['$ref'])->toBe('#/components/schemas/InternalBillingLlmRates')
                ->and($reservation['properties']['max_price']['oneOf'][1]['maxProperties'])->toBe(0)
                ->and($rates['required'])->toBe(['prompt', 'completion', 'request'])
                ->and($rates['properties'])->not->toHaveKey('total')
                ->and($limits['properties']['max_powered_ms']['exclusiveMinimum'])->toBe(5000)
                ->and($limits['properties']['cleanup_grace_ms']['const'])->toBe(5000);
        }

        expect(file_get_contents(OpenApiContractPath::resolve('docs')))
            ->toBe(file_get_contents(OpenApiContractPath::resolve('contracts')));
    });

    it('documents the four internal billing routes as signature-only internal operations', function (): void {
        $operations = [
            '/internal/v1/billing/admissions/check' => ['checkAdmissionBilling', 'InternalBillingAdmissionResource', true],
            '/internal/v1/billing/reservations' => ['reserveBilling', 'InternalBillingReservationResource', true],
            '/internal/v1/billing/reservations/{reservation_id}/settle' => ['settleBilling', 'InternalBillingSettleResource', false],
            '/internal/v1/billing/reservations/{reservation_id}/release' => ['releaseBilling', 'InternalBillingReleaseResource', false],
        ];

        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);
            $schemas = $document['components']['schemas'];
            $parameters = $document['components']['parameters'];
            $scheme = $document['components']['securitySchemes']['billingServiceSignature'];

            expect($scheme['type'])->toBe('apiKey')
                ->and($scheme['in'])->toBe('header')
                ->and($scheme['name'])->toBe('X-Envai-Billing-Signature');

            foreach ($operations as $path => [$operationId, $resource, $notice]) {
                $pathItem = $document['paths'][$path];
                $operation = $pathItem['post'];

                expect($pathItem['servers'][0]['url'])->toBe('http://control-plane')
                    ->and($pathItem['servers'][0]['description'])->toBe('Private control-plane network only; not routed by public edge')
                    ->and($pathItem['x-internal'])->toBeTrue()
                    ->and($operation['operationId'])->toBe($operationId)
                    ->and($operation['x-internal'])->toBeTrue()
                    ->and($operation['tags'])->toBe(['Internal billing'])
                    ->and($operation['security'])->toBe([['billingServiceSignature' => []]])
                    ->and($operation['responses']['200']['content']['application/json']['schema']['$ref'])
                    ->toBe('#/components/schemas/'.$resource)
                    ->and($operation['responses']['503']['$ref'])
                    ->toBe('#/components/responses/InternalBillingUnavailableResponse');

                if ($notice) {
                    expect($operation['responses']['402']['$ref'])
                        ->toBe('#/components/responses/InternalBillingNoticeErrorResponse');
                }

                $headerRefs = array_column($operation['parameters'], '$ref');

                foreach (['BillingAudienceHeader', 'BillingTimestampHeader', 'BillingNonceHeader', 'BillingSignatureHeader'] as $header) {
                    expect($headerRefs)->toContain('#/components/parameters/'.$header)
                        ->and($parameters[$header]['in'])->toBe('header')
                        ->and($parameters[$header]['required'])->toBeTrue();
                }
            }

            foreach (['InternalBillingReserveRequest', 'InternalBillingSettleRequest', 'InternalBillingReleaseRequest'] as $request) {
                expect($schemas[$request]['additionalProperties'])->toBeFalse()
                    ->and($schemas[$request]['dependentRequired'])->toBe(['claim_token' => ['claim_fence'], 'claim_fence' => ['claim_token']])
                    ->and($schemas[$request]['properties'])->not->toHaveKey('max_amount')
                    ->and($schemas[$request]['properties'])->not->toHaveKey('prompt');
            }

            expect($schemas['InternalBillingAdmissionResource']['properties']['data']['properties']['allowed']['const'])->toBeTrue()
                ->and($schemas['InternalBillingError']['properties']['error']['properties']['type']['const'])->toBe('billing_error')
                ->and($schemas['InternalBillingError']['properties']['error']['properties']['details']['oneOf'][1]['properties']['notice']['$ref'])
                ->toBe('#/components/schemas/InternalBillingNotice')
                ->and($schemas['InternalBillingSettleResource']['properties']['data']['required'])->toBe(['reservation_id', 'status', 'notices'])
                ->and($schemas['InternalBillingSettleResource']['properties']['data']['properties']['status']['enum'])->toBe(['settled', 'unknown'])
                ->and($schemas['InternalBillingReleaseResource']['properties']['data']['properties']['status']['const'])->toBe('released')
                ->and($schemas['InternalBillingCompanyNotice']['properties'])->not->toHaveKey('amount')
                ->and($schemas['InternalBillingCompanyNotice']['properties']['currency']['const'])->toBe('EUR')
                ->and($schemas['InternalBillingScopedNotice']['properties']['remaining']['pattern'])
                ->toBe('^(?:0|[1-9][0-9]{0,17})(?:\\.[0-9]{1,12})?$')
                ->and($schemas['InternalBillingReservation']['properties']['currency']['const'])->toBe('EUR')
                ->and($schemas['InternalBillingScopedNotice']['properties']['currency']['const'])->toBe('EUR');
        }

        expect(file_get_contents(OpenApiContractPath::resolve('docs')))
            ->toBe(file_get_contents(OpenApiContractPath::resolve('contracts')));
    });

    it('keeps both contract copies byte identical', function (): void {
        expect(hash_file('sha256', OpenApiContractPath::resolve('docs')))
            ->toBe(hash_file('sha256', OpenApiContractPath::resolve('contracts')));
    });

    it('covers every control plane route of the running application', function (): void {
        $document = openApiDocument('contracts');
        $paths = $document['paths'];
        $missing = [];

        foreach (Route::getRoutes()->getRoutes() as $route) {
            $uri = $route->uri();

            if (! str_starts_with($uri, 'api/') || $uri === 'api/') {
                continue;
            }

            foreach ($route->methods() as $method) {
                if ($method === 'HEAD' || $method === 'OPTIONS') {
                    continue;
                }

                $contractPath = openApiContractPath($uri);

                if (! isset($paths[$contractPath][strtolower($method)])) {
                    $missing[] = strtoupper($method).' /'.$contractPath;
                }
            }
        }

        expect($missing)->toBe([]);
    });

    it('declares the tenancy principals and their boundaries', function (): void {
        $document = openApiDocument('contracts');
        $schemes = $document['components']['securitySchemes'];

        expect(array_keys($schemes))->toContain('bearerAuth', 'session', 'internalServiceBearer');

        foreach (['/auth/login', '/api-keys', '/api-keys/{key_id}', '/companies/{company_id}'] as $path) {
            foreach ($document['paths'][$path] as $method => $operation) {
                if (! is_array($operation) || ! isset($operation['security'])) {
                    continue;
                }

                expect($operation['security'])->each(fn ($security) => expect($security->value)->not->toHaveKey('bearerAuth'));
            }
        }

        $projectHeader = $document['components']['parameters']['ProjectHeader'];

        expect($projectHeader['in'])->toBe('header')
            ->and($projectHeader['required'])->toBeFalse()
            ->and($projectHeader['name'])->toBe('X-Envai-Project-Id');
    });

    it('documents guest email verification with a minimal confirmed result', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);
            $operation = $document['paths']['/auth/email/verify/{id}/{hash}']['get'];
            $parameters = $document['components']['parameters'];
            $schema = $document['components']['schemas']['EmailVerificationResource'];

            expect($operation['security'])->toBe([])
                ->and(array_column($operation['parameters'], '$ref'))->toBe([
                    '#/components/parameters/EmailVerificationId',
                    '#/components/parameters/EmailVerificationHash',
                    '#/components/parameters/EmailVerificationExpires',
                    '#/components/parameters/EmailVerificationSignature',
                ])
                ->and($parameters['EmailVerificationId']['schema']['pattern'])->toBe('^usr_[0-7][0-9A-HJKMNP-TV-Za-hjkmnp-tv-z]{25}$')
                ->and($parameters['EmailVerificationId']['schema']['example'])->toBe('usr_01ARZ3NDEKTSV4RRFFQ69G5FAV')
                ->and($parameters['EmailVerificationHash']['schema']['pattern'])->toBe('^[0-9a-f]{40}$')
                ->and($parameters['EmailVerificationExpires']['in'])->toBe('query')
                ->and($parameters['EmailVerificationExpires']['required'])->toBeTrue()
                ->and($parameters['EmailVerificationExpires']['schema']['type'])->toBe('integer')
                ->and($parameters['EmailVerificationSignature']['in'])->toBe('query')
                ->and($parameters['EmailVerificationSignature']['required'])->toBeTrue()
                ->and($parameters['EmailVerificationSignature']['schema']['pattern'])->toBe('^[0-9a-f]{64}$')
                ->and($operation['responses']['200']['content']['application/json']['schema']['$ref'])
                ->toBe('#/components/schemas/EmailVerificationResource')
                ->and($schema['additionalProperties'])->toBeFalse()
                ->and($schema['required'])->toBe(['data'])
                ->and($schema['properties']['data']['additionalProperties'])->toBeFalse()
                ->and($schema['properties']['data']['required'])->toBe(['email_verified'])
                ->and($schema['properties']['data']['properties'])->toHaveCount(1)
                ->and($schema['properties']['data']['properties']['email_verified']['const'])->toBeTrue();

            expect($document['paths']['/auth/register']['post']['security'])->toBe([])
                ->and($document['paths']['/auth/register']['post']['description'])->toContain('does not authenticate')
                ->and($document['paths']['/auth/register']['post']['responses']['201']['description'])->toContain('not authenticated')
                ->and($document['paths']['/auth/email/verification-notification']['post']['security'])->toBe([['session' => []]])
                ->and($document['paths']['/auth/email/verification-notification']['post']['responses'])->toHaveKey('419');
        }
    });

    it('keeps the tenancy resource shapes aligned with the runtime', function (): void {
        $document = openApiDocument('contracts');
        $schemas = $document['components']['schemas'];

        foreach (['Workspace', 'Chat', 'Agent', 'Team', 'ApiKey'] as $schema) {
            expect($schemas[$schema]['required'])->toContain('project_id');
            expect($schemas[$schema]['properties'])->toHaveKey('created_by_user_id');
            expect($schemas[$schema]['properties']['created_by_user_id']['type'])->toContain('null');
        }

        expect($schemas['Completion']['required'])->toContain('project_id', 'api_key_id');
        expect($schemas['Completion']['properties']['user_id']['type'])->toContain('null');

        expect($schemas['Chat']['properties']['team_id']['description'])->toContain('immutable');
        expect($schemas['ApiKey']['properties']['scopes']['items']['enum'])->toBe(['completions:write']);
        expect($schemas['CompanyMember']['properties']['role']['enum'])->toBe(['user', 'admin']);
        expect($schemas['CompanyInvitation']['properties']['status']['enum'])->toBe(['pending', 'accepted', 'revoked', 'expired']);
        expect($schemas['UsageReportDay']['properties']['by_project']['type'])->toContain('null');
        expect($schemas['UsageMoney']['properties']['amount']['type'])->toBe('string');
        expect($schemas['CleanupIntentState']['properties']['status']['enum'])->toBe(['pending', 'processing', 'completed', 'failed']);
    });

    it('documents filtering accepted invitations out of the company invitation list', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);
            $parameters = $document['components']['parameters'];
            $operation = $document['paths']['/companies/{company_id}/invitations']['get'];
            $refs = array_column($operation['parameters'], '$ref');

            expect($parameters['ExcludeAcceptedInvitationsQuery']['name'])->toBe('exclude_accepted')
                ->and($parameters['ExcludeAcceptedInvitationsQuery']['in'])->toBe('query')
                ->and($parameters['ExcludeAcceptedInvitationsQuery']['required'])->toBeFalse()
                ->and($parameters['ExcludeAcceptedInvitationsQuery']['schema'])->toBe(['type' => 'integer', 'enum' => [0, 1], 'default' => 0])
                ->and($refs)->toContain('#/components/parameters/ExcludeAcceptedInvitationsQuery')
                ->and($operation['responses']['422']['$ref'])->toBe('#/components/responses/ValidationError');
        }

        expect(file_get_contents(OpenApiContractPath::resolve('docs')))
            ->toBe(file_get_contents(OpenApiContractPath::resolve('contracts')));
    });

    it('carries project and key provenance on internal wiki dispatch without user identity', function (): void {
        $document = openApiDocument('contracts');

        $dispatch = $document['components']['schemas']['InternalWikiDispatchRequest'];
        expect($dispatch['required'])->toContain('project_id', 'api_key_id', 'workspace_id', 'actor', 'action', 'arguments')
            ->and($dispatch['properties'])->not->toHaveKey('user_id');
    });

    it('preserves preparation and native and legacy protected snapshot reads in both copies', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $schemas = openApiDocument($copy)['components']['schemas'];
            $resolve = $schemas['InternalAttachmentResolveRequest'];
            $nativeFields = ['input_id', 'attachment_id', 'revision', 'sha256', 'bytes'];
            $contentAlternatives = $resolve['properties']['content']['oneOf'];

            expect($resolve['required'])->toBe(['project_id', 'api_key_id', 'workspace_id', 'chat_id'])
                ->and($resolve['properties'])->not->toHaveKey('user_id')
                ->and(array_column($resolve['oneOf'], 'required'))->toBe([['message', 'idempotency_key', 'attachment_ids'], ['content']])
                ->and($contentAlternatives)->toHaveCount(4)
                ->and($contentAlternatives[0]['required'])->toBe($nativeFields)
                ->and(array_keys($contentAlternatives[0]['properties']))->toBe($nativeFields)
                ->and($contentAlternatives[0]['additionalProperties'])->toBeFalse()
                ->and($contentAlternatives[0]['properties']['bytes']['minimum'])->toBe(0)
                ->and($contentAlternatives[1]['required'])->toBe([...$nativeFields, 'purpose', 'turn_id', 'claim_token', 'fence'])
                ->and($contentAlternatives[1]['properties']['purpose']['const'])->toBe('protected_text')
                ->and($contentAlternatives[2]['required'])->toBe([...$nativeFields, 'purpose', 'turn_id', 'claim_token', 'fence'])
                ->and($contentAlternatives[2]['properties']['purpose']['const'])->toBe('direct_text')
                ->and($contentAlternatives[2]['properties']['bytes']['minimum'])->toBe(1)
                ->and($contentAlternatives[2]['properties']['fence']['minimum'])->toBe(1);

            $legacy = $schemas['InternalAttachmentResolveLegacyData'];
            expect($legacy['anyOf'])->toHaveCount(2)
                ->and($legacy['anyOf'][0]['required'])->toContain('message', 'prepared_input', 'manifest', 'accepted')
                ->and($legacy['anyOf'][1]['required'])->toContain('attachment_id', 'data_base64', 'sha256')
                ->and($legacy['additionalProperties'])->toBeFalse()
                ->and($legacy['properties'])->not->toHaveKey('status')
                ->and($legacy['properties'])->not->toHaveKey('text')
                ->and($legacy['properties']['project_id']['type'])->toBe('string')
                ->and($legacy['properties']['api_key_id']['type'])->toBe('string')
                ->and($legacy['properties']['original_name']['description'])->toContain('protected.pdf')
                ->and($legacy['properties']['original_name']['description'])->toContain('protected.txt')
                ->and($legacy['properties']['mode']['enum'])->toBe(['protected_text', 'direct_text'])
                ->and($legacy['properties']['mode']['description'])->toContain('direct-text')
                ->and($legacy['properties']['mode']['description'])->toContain('native reads never return');
        }
    });

    it('requires an active turn claim for internal OCR polls without adding a public upload mode', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);
            $schemas = $document['components']['schemas'];
            $resolve = $schemas['InternalAttachmentResolveRequest'];
            $ocr = $schemas['InternalAttachmentOcrPollRequest'];

            expect($resolve['properties']['content']['oneOf'][3]['$ref'])->toBe('#/components/schemas/InternalAttachmentOcrPollRequest')
                ->and($resolve['if']['properties']['content']['properties']['purpose']['const'])->toBe('ocr_text')
                ->and(array_column($resolve['oneOf'][1]['not']['anyOf'], 'required'))->toBe([['message'], ['idempotency_key'], ['attachment_ids'], ['reasoning_effort'], ['context_digest'], ['context_summary'], ['protected_context_digest'], ['tool_pii_digest'], ['client_turn_context_digest'], ['max_output_tokens'], ['replay_only']])
                ->and(array_column($resolve['then']['not']['anyOf'], 'required'))->toBe([
                    ['anonymize'], ['dictionary'], ['model'], ['native_tasks'], ['strict_model'], ['user_id'],
                ])
                ->and($ocr['additionalProperties'])->toBeFalse()
                ->and($ocr['required'])->toBe(['input_id', 'attachment_id', 'revision', 'sha256', 'bytes', 'purpose', 'turn_id', 'claim_token', 'fence'])
                ->and($ocr['properties']['purpose']['const'])->toBe('ocr_text')
                ->and($ocr['properties']['bytes']['minimum'])->toBe(1)
                ->and($ocr['properties']['fence'])->toBe(['type' => 'integer', 'minimum' => 1])
                ->and($ocr['properties']['claim_token']['writeOnly'])->toBeTrue()
                ->and($schemas['InternalAttachmentManifest']['properties']['mode']['enum'])->toContain('ocr_text')
                ->and($schemas['InternalAttachmentManifest']['properties']['mode']['enum'])->toContain('direct_text')
                ->and($schemas['InternalAttachmentManifest']['properties']['original_name']['description'])->toContain('protected.txt')
                ->and($schemas['Capabilities']['properties']['features']['description'])->toContain('chat_attachment_ocr_pii')
                ->and($schemas['Capabilities']['properties']['features']['description'])->toContain('chat_attachment_direct_text_pii')
                ->and($schemas['CapabilitiesLegacy']['properties']['features']['items']['enum'])->not->toContain('chat_attachment_ocr_pii')
                ->and($schemas['CapabilitiesLegacy']['properties']['features']['items']['enum'])->not->toContain('chat_attachment_direct_text_pii')
                ->and($schemas['ChatAttachmentUploadRequest']['properties']['mode']['enum'])->toBe(['native', 'protected_text'])
                ->and($schemas['ChatAttachmentUploadRequest']['properties']['mode']['description'])->toContain('deprecated protected_text')
                ->and($schemas['ChatAttachment']['properties']['mode']['deprecated'])->toBeTrue();
        }
    });

    it('documents the distinct internal read-only reasoning replay endpoint and its policy', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);
            $schemas = $document['components']['schemas'];
            $replay = $document['paths']['/internal/chat-attachments/replay']['post'];
            $request = $schemas['InternalAttachmentReplayRequest']['allOf'];
            $response = $schemas['InternalAttachmentReplayResource']['properties']['data']['allOf'];
            $resolve = $schemas['InternalAttachmentResolveRequest'];

            expect($replay['security'])->toBe([['internalServiceBearer' => []]])
                ->and($replay['requestBody']['content']['application/json']['schema']['$ref'])->toBe('#/components/schemas/InternalAttachmentReplayRequest')
                ->and($replay['responses'][200]['content']['application/json']['schema']['$ref'])->toBe('#/components/schemas/InternalAttachmentReplayResource')
                ->and($replay['responses'][200]['headers']['Cache-Control']['required'])->toBeTrue()
                ->and($replay['responses'][404]['description'])->toContain('reasoning_replay_not_accepted')
                ->and($replay['responses'][409]['description'])->toContain('idempotency_conflict')
                ->and($request[0]['$ref'])->toBe('#/components/schemas/InternalAttachmentResolveRequest')
                ->and($request[1]['required'])->toBe(['message', 'idempotency_key', 'attachment_ids'])
                ->and($request[1]['not']['required'])->toBe(['content'])
                ->and($request[1]['properties']['replay_only']['const'])->toBeTrue()
                ->and($resolve['dependentRequired']['reasoning_effort'])->toBe(['model'])
                ->and($resolve['properties']['reasoning_effort']['enum'])->toBe(['default', 'none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'])
                ->and($schemas['InternalAttachmentResolveLegacyData']['properties']['reasoning_effort']['enum'])->toBe($resolve['properties']['reasoning_effort']['enum'])
                ->and($response[0]['$ref'])->toBe('#/components/schemas/InternalAttachmentResolveLegacyData')
                ->and($response[1]['required'])->toContain('accepted')
                ->and($response[1]['properties']['accepted']['const'])->toBeTrue()
                ->and($response[1]['not']['required'])->toBe(['data_base64']);
        }
    });

    it('documents exact imported client context, standalone summaries and output caps in both contracts', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);
            $schemas = $document['components']['schemas'];
            $route = $document['paths']['/atp/v3/chats/{chat_id}/context-import']['post'];
            $request = $schemas['ClientContextImportRequest'];
            $receipt = $schemas['ClientContextImportReceipt'];
            $assistant = $schemas['ClientContextImportAssistant'];
            $tool = $schemas['ClientContextImportTool'];
            $public = $schemas['ChatMessageRequest'];
            $internal = $schemas['InternalAttachmentResolveRequest'];
            $ack = $schemas['ChatMessageAccepted'];
            $prepared = $schemas['InternalAttachmentResolveLegacyData'];
            $digestPattern = '^[a-f0-9]{64}$';

            expect($route['security'])->toBe([['bearerAuth' => []]])
                ->and($route['requestBody']['content']['application/json']['schema']['$ref'])->toBe('#/components/schemas/ClientContextImportRequest')
                ->and($route['responses'][200]['content']['application/json']['schema']['$ref'])->toBe('#/components/schemas/ClientContextImportReceipt')
                ->and($route['responses'][200]['headers']['Cache-Control']['schema']['const'])->toBe('no-store')
                ->and($route['responses'][409]['description'])->toContain('context_import_conflict')
                ->and($route['description'])->toContain('8 MiB')->toContain('128 KiB')->toContain('JCS')->toContain('never executes historical tool calls')
                ->and($request['additionalProperties'])->toBeFalse()
                ->and($request['required'])->toBe(['messages'])
                ->and($request['properties']['messages']['maxItems'])->toBe(4096)
                ->and(array_column($request['properties']['messages']['items']['oneOf'], '$ref'))->toBe(['#/components/schemas/ClientContextImportUser', '#/components/schemas/ClientContextImportAssistant', '#/components/schemas/ClientContextImportTool'])
                ->and($assistant['properties']['tool_calls']['maxItems'])->toBe(64)
                ->and($assistant['properties']['tool_calls']['items']['properties']['name']['pattern'])->toBe('^pi_[a-f0-9]{40}$')
                ->and($assistant['properties']['tool_calls']['items']['properties']['arguments']['type'])->toBe('object')
                ->and($tool['required'])->toBe(['role', 'content', 'tool_call_id'])
                ->and($receipt['required'])->toBe(['status', 'chat_id', 'context_digest'])
                ->and($receipt['properties']['status']['const'])->toBe('imported')
                ->and($receipt['properties']['context_digest']['pattern'])->toBe($digestPattern);
            foreach ([$public, $internal] as $schema) {
                foreach (['context_digest', 'context_summary', 'max_output_tokens'] as $field) {
                    expect($schema['dependentRequired'][$field])->toBe(['model']);
                }
                expect($schema['properties']['context_digest']['pattern'])->toBe($digestPattern)
                    ->and($schema['properties']['context_summary']['const'])->toBeTrue()
                    ->and($schema['properties']['max_output_tokens']['type'])->toBe('integer')
                    ->and($schema['properties']['max_output_tokens']['minimum'])->toBe(1);
            }
            foreach ([$ack, $prepared] as $schema) {
                expect($schema['properties']['context_digest']['pattern'])->toBe($digestPattern)
                    ->and($schema['properties']['context_summary']['const'])->toBeTrue()
                    ->and($schema['properties']['max_output_tokens']['minimum'])->toBe(1);
            }
            expect($public['allOf'][0]['then']['properties']['attachment_ids']['maxItems'])->toBe(0)
                ->and($public['allOf'][0]['then']['properties']['anonymize']['const'])->toBeFalse()
                ->and($public['allOf'][0]['then']['properties']['dictionary']['maxProperties'])->toBe(0)
                ->and($public['allOf'][1]['not']['required'])->toBe(['context_digest', 'context_summary'])
                ->and($internal['allOf'][0]['then']['not']['required'])->toBe(['context_digest'])
                ->and($internal['allOf'][0]['then']['properties']['attachment_ids']['maxItems'])->toBe(0)
                ->and($schemas['Capabilities']['properties']['features']['description'])->toContain('client_context_import_v1')->toContain('client_context_summary_v1')->toContain('turn_max_output_tokens_override');
            expect($schemas['CapabilitiesLegacy']['properties']['features']['items']['enum'])->not->toContain('client_context_import_v1')->not->toContain('client_context_summary_v1')->not->toContain('turn_max_output_tokens_override');
        }
    });

    it('discriminates OCR 200 responses by status and permits text only when ready', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);
            $schemas = $document['components']['schemas'];
            $operation = $document['paths']['/internal/chat-attachments/resolve']['post'];
            $success = $operation['responses']['200'];
            $cache = $success['headers']['Cache-Control'];
            $pattern = '~'.$cache['schema']['pattern'].'~';
            $resource = $schemas['InternalAttachmentResolveResource'];
            $ocr = $schemas['InternalAttachmentOcrPollData'];
            $binding = ['status', 'input_id', 'attachment_id', 'revision', 'sha256', 'bytes', 'turn_id'];

            expect($operation['security'])->toBe([['internalServiceBearer' => []]])
                ->and($operation['requestBody']['content']['application/json']['schema']['$ref'])->toBe('#/components/schemas/InternalAttachmentResolveRequest')
                ->and($success['content']['application/json']['schema']['$ref'])->toBe('#/components/schemas/InternalAttachmentResolveResource')
                ->and($cache['required'])->toBeTrue()
                ->and(preg_match($pattern, 'no-store'))->toBe(1)
                ->and(preg_match($pattern, 'no-store, private'))->toBe(1)
                ->and(preg_match($pattern, 'private'))->toBe(0)
                ->and($resource['required'])->toBe(['data'])
                ->and($resource['additionalProperties'])->toBeFalse()
                ->and(array_column($resource['properties']['data']['oneOf'], '$ref'))->toBe([
                    '#/components/schemas/InternalAttachmentResolveLegacyData',
                    '#/components/schemas/InternalAttachmentOcrPollData',
                ])
                ->and($ocr['required'])->toBe($binding)
                ->and(array_keys($ocr['properties']))->toBe([...$binding, 'text'])
                ->and($ocr['additionalProperties'])->toBeFalse()
                ->and($ocr['properties']['text']['type'])->toBe('string')
                ->and($ocr['oneOf'])->toBe([
                    ['properties' => ['status' => ['const' => 'pending']], 'not' => ['required' => ['text']]],
                    ['properties' => ['status' => ['const' => 'ready']], 'required' => ['text']],
                    ['properties' => ['status' => ['const' => 'failed']], 'not' => ['required' => ['text']]],
                ]);
        }
    });

    it('documents the bounded optional image idempotency header and status correlation hash without exposing raw keys', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);
            $schemas = $document['components']['schemas'];
            $header = $document['components']['parameters']['IdempotencyKeyHeader'];
            $post = $document['paths']['/images/generations']['post'];
            $get = $document['paths']['/images/generations/{record}']['get'];
            $statusRecord = $schemas['ImageGenerationStatusRecord'];

            expect($header['name'])->toBe('Idempotency-Key')
                ->and($header['in'])->toBe('header')
                ->and($header['required'])->toBeFalse()
                ->and($header['schema'])->toBe([
                    'type' => 'string',
                    'minLength' => 1,
                    'maxLength' => 255,
                    'pattern' => '^[!-~]+$',
                ])
                ->and(array_column($post['parameters'], '$ref'))->toContain('#/components/parameters/IdempotencyKeyHeader')
                ->and($post['responses']['202']['content']['application/json']['schema']['$ref'])
                ->toBe('#/components/schemas/ImageGenerationAcceptedResource')
                ->and($schemas['ImageGenerationAcceptedResource']['properties']['data']['$ref'])
                ->toBe('#/components/schemas/ImageGenerationAcceptedRecord')
                ->and($get['security'])->toBe([['session' => []], ['bearerAuth' => []]])
                ->and($get['security'])->not->toContain([])
                ->and($get['responses']['200']['content']['application/json']['schema']['$ref'])
                ->toBe('#/components/schemas/ImageGenerationStatusResource')
                ->and($schemas['ImageGenerationStatusResource']['properties']['data']['$ref'])
                ->toBe('#/components/schemas/ImageGenerationStatusRecord')
                ->and($statusRecord['required'])->not->toContain('idempotency_key_hash')
                ->and($statusRecord['properties']['idempotency_key_hash'])->toMatchArray([
                    'type' => 'string',
                    'readOnly' => true,
                    'minLength' => 64,
                    'maxLength' => 64,
                    'pattern' => '^[a-f0-9]{64}$',
                ])
                ->and(array_keys($statusRecord['properties']))->not->toContain('idempotency_key');

            foreach (['ImageGenerationRequest', 'ImageGenerationAcceptedRecord', 'ImageGenerationAcceptedResource', 'ImageGenerationStatusResource'] as $schema) {
                expect(array_keys($schemas[$schema]['properties']))
                    ->not->toContain('idempotency_key_hash')
                    ->not->toContain('idempotency_key');
            }
        }
    });
});

function openApiContractPath(string $uri): string
{
    $parameters = [
        'workspace' => 'workspace_id',
        'cron' => 'cron_id',
        'chat' => 'chat_id',
        'agent' => 'agent_id',
        'team' => 'team_id',
        'apiKey' => 'key_id',
        'completion' => 'completion_id',
        'tool' => 'name',
        'company' => 'company_id',
        'project' => 'project_id',
        'user' => 'user_id',
        'invitation' => 'invitation_id',
    ];

    $path = preg_replace_callback('/\{([^}]+)\}/', static fn (array $matches): string => '{'.($parameters[$matches[1]] ?? $matches[1]).'}', $uri);

    if (str_starts_with($path, 'api/v1/')) {
        $path = substr($path, strlen('api/v1'));
    }

    return '/'.ltrim($path, '/');
}

it('documents every log representation, the multiselect filters and the retained metadata analytics contract', function (): void {
    foreach (['docs', 'contracts'] as $copy) {
        $document = openApiDocument($copy);
        $operation = $document['paths']['/projects/{project_id}/logs']['get'];
        $schemas = $document['components']['schemas'];
        $parameters = $document['components']['parameters'];
        $parameterRefs = array_column($operation['parameters'], '$ref');

        expect($parameters['ProjectLogsView']['schema']['enum'])->toBe(['events', 'analytics', 'filters'])
            ->and($operation['responses']['200']['content']['application/json']['schema']['oneOf'])->toHaveCount(3)
            ->and($schemas['ProjectActivityAnalytics']['required'])->toBe(['window', 'coverage', 'daily', 'event_types', 'tools', 'failures', 'durations', 'file_reads'])
            ->and($schemas['ProjectActivityAnalytics']['properties']['daily']['maxItems'])->toBe(90)
            ->and($schemas['ProjectActivityAnalytics']['properties']['coverage']['properties']['execution_history_complete']['const'])->toBeFalse()
            ->and($schemas['ActivityDurationDistribution']['properties']['buckets']['maxItems'])->toBe(8)
            ->and($schemas['ActivityToolGroups']['properties']['items']['maxItems'])->toBe(50)
            ->and($schemas['ProjectEventTypeFilters']['required'])->toBe(['types'])
            ->and($schemas['ProjectEventTypeFilters']['properties']['types']['maxItems'])->toBe(1000)
            ->and($schemas['ProjectEventTypeFilters']['properties']['types']['items']['minLength'])->toBe(1)
            ->and($schemas['ProjectEventTypeFilters']['properties']['types']['items']['maxLength'])->toBe(80)
            ->and($schemas['ProjectEventTypeFiltersResource']['properties']['data']['$ref'])->toBe('#/components/schemas/ProjectEventTypeFilters')
            ->and($parameterRefs)->toContain('#/components/parameters/ReportTypes', '#/components/parameters/ReportWorkspaceIds', '#/components/parameters/ReportApiKeyIds');

        foreach (['ReportTypes' => 'types[]', 'ReportWorkspaceIds' => 'workspace_ids[]', 'ReportApiKeyIds' => 'api_key_ids[]'] as $parameter => $name) {
            expect($parameters[$parameter]['name'])->toBe($name)
                ->and($parameters[$parameter]['style'])->toBe('form')
                ->and($parameters[$parameter]['explode'])->toBeTrue()
                ->and($parameters[$parameter]['schema']['type'])->toBe('array')
                ->and($parameters[$parameter]['schema']['minItems'])->toBe(1)
                ->and($parameters[$parameter]['schema']['maxItems'])->toBe(50)
                ->and($parameters[$parameter]['schema']['uniqueItems'])->toBeTrue();
        }
    }

    expect(file_get_contents(OpenApiContractPath::resolve('docs')))->toBe(file_get_contents(OpenApiContractPath::resolve('contracts')));
});

it('documents project-scoped manual chat cron management without exposing private proofs', function (): void {
    $manualPaths = [
        '/workspaces/{workspace_id}/crons' => ['get'],
        '/workspaces/{workspace_id}/crons/{cron_id}' => ['get', 'patch', 'delete'],
    ];
    $privatePaths = [
        '/internal/v1/crons/tool',
        '/internal/v1/crons/occurrences/{occurrence_id}/resolve',
        '/internal/v1/crons/occurrences/{occurrence_id}/admit',
        '/internal/v1/crons/occurrences/{occurrence_id}/deliver',
    ];
    $privateProperties = [
        'project_id',
        'api_key_id',
        'execution_api_key_id',
        'user_id',
        'turn_id',
        'call_id',
        'claim_token',
        'fence',
        'lease_token',
        'service_hmac',
        'journal_proof',
        'secret',
    ];

    foreach (['docs', 'contracts'] as $copy) {
        $document = openApiDocument($copy);
        $paths = $document['paths'];
        $cronProperties = array_keys($document['components']['schemas']['ChatCron']['properties']);

        foreach ($manualPaths as $path => $methods) {
            foreach ($methods as $method) {
                $operation = $paths[$path][$method];
                $parameterRefs = array_column($operation['parameters'], '$ref');

                expect($operation['security'])->toContain(['session' => []], ['bearerAuth' => []])
                    ->and($parameterRefs)->toContain('#/components/parameters/ProjectHeader')
                    ->and($operation['description'])->toContain('origin');
            }
        }

        expect($paths['/workspaces/{workspace_id}/crons'])->not->toHaveKey('post');

        foreach ($privatePaths as $path) {
            expect($paths)->not->toHaveKey($path);
        }

        foreach ($privateProperties as $property) {
            expect($cronProperties)->not->toContain($property);
        }

        expect($cronProperties)->toContain('origin_chat_id');
    }
});

it('keeps reported problems optional and exclusive to the wiki operation resource', function (): void {
    $wikiPath = dirname(OpenApiContractPath::resolve('contracts')).'/wiki.json';
    $wiki = json_decode(file_get_contents($wikiPath) ?: '', true, 512, JSON_THROW_ON_ERROR);
    $wikiOperation = $wiki['$defs']['WikiOperation'];
    $wikiProblem = $wiki['$defs']['ReportedProblem'];

    expect($wikiOperation['required'])->not->toContain('reported_problems')
        ->and($wikiOperation['properties']['reported_problems']['type'])->toBe('array')
        ->and($wikiOperation['properties']['reported_problems']['items']['$ref'])->toBe('#/$defs/ReportedProblem')
        ->and($wikiProblem['required'])->toBe(['file_id', 'message'])
        ->and($wikiProblem['properties']['message']['minLength'])->toBe(1)
        ->and($wikiProblem['properties']['message']['maxLength'])->toBe(2000)
        ->and($wikiProblem['properties']['message']['pattern'])->toBe('^[^\\u0000]+$')
        ->and($wiki['$defs']['WikiOperationEvent']['properties'])->not->toHaveKey('reported_problems')
        ->and($wiki['$defs']['PhaseResult']['properties'])->not->toHaveKey('reported_problems');

    foreach (['docs', 'contracts'] as $copy) {
        $document = openApiDocument($copy);
        $schemas = $document['components']['schemas'];

        expect($schemas['WikiOperation']['required'])->not->toContain('reported_problems')
            ->and($schemas['WikiOperation']['properties']['reported_problems']['items']['$ref'])->toBe('#/components/schemas/ReportedProblem')
            ->and($schemas['ReportedProblem']['required'])->toBe(['file_id', 'message'])
            ->and($schemas['ReportedProblem']['properties']['message']['minLength'])->toBe(1)
            ->and($schemas['ReportedProblem']['properties']['message']['maxLength'])->toBe(2000)
            ->and($schemas['ReportedProblem']['properties']['message']['pattern'])->toBe('^[^\\u0000]+$')
            ->and($schemas['WikiOperationEvent']['properties'])->not->toHaveKey('reported_problems')
            ->and($schemas['PhaseResult']['properties'])->not->toHaveKey('reported_problems')
            ->and($schemas['PhaseResult']['properties'])->not->toHaveKey('message')
            ->and($schemas['FileOutcome']['properties'])->not->toHaveKey('message')
            ->and($schemas['FileOutcome']['properties'])->not->toHaveKey('error_message');
    }
});

it('preserves native tasks cron and billing contracts together', function (): void {
    foreach (['docs', 'contracts'] as $copy) {
        $document = openApiDocument($copy);
        foreach (['/atp/v3/chats/{chat_id}/jobs', '/atp/v3/chats/{chat_id}/classify-choice', '/workspaces/{workspace_id}/crons', '/internal/v1/billing/reservations'] as $path) {
            expect($document['paths'])->toHaveKey($path);
        }
        foreach (['classify-phase', 'classify-choice'] as $operation) {
            expect($document['paths']['/atp/v3/chats/{chat_id}/'.$operation]['post']['responses']['402']['$ref'])
                ->toBe('#/components/responses/BillingErrorResponse');
        }
        foreach (['InternalBillingReserveRequest', 'InternalBillingSettleRequest', 'InternalBillingReleaseRequest'] as $schema) {
            expect($document['components']['schemas'][$schema]['properties']['origin_type']['enum'])
                ->toContain('turn', 'classification', 'wiki_operation');
        }
    }

    $events = json_decode(file_get_contents(dirname(OpenApiContractPath::resolve('contracts')).'/events.json') ?: '', true, 512, JSON_THROW_ON_ERROR);
    $variants = $events['$defs']['Event']['oneOf'];
    $unknown = array_pop($variants);
    $known = array_map(fn (array $variant): string => $variant['allOf'][1]['properties']['type']['const'], $variants);
    $excluded = $unknown['allOf'][1]['not']['properties']['type']['enum'];

    foreach (['task.started', 'task.event', 'task.completed', 'task.failed', 'task.cancelled', 'chat.delivery.queued', 'chat.delivery.delivered', 'chat.cron.wakeup', 'billing.limit_reached', 'billing.credit_exhausted'] as $type) {
        expect($known)->toContain($type)
            ->and($excluded)->toContain($type)
            ->and($events['$defs'])->toHaveKey($type);
    }
});

it('documents exact per-turn model errors and selectable catalog guidance', function (): void {
    foreach (['docs', 'contracts'] as $copy) {
        $document = openApiDocument($copy);
        $operation = $document['paths']['/atp/v3/chats/{chat_id}/messages']['post'];
        $request = $document['components']['schemas']['ChatMessageRequest'];
        $llm = $document['components']['schemas']['LlmModelEntry'];

        expect($operation['description'])->toContain('strict_model_unavailable', 'model_catalog_unavailable', 'no `model_not_selectable` error')
            ->and($request['properties'])->toHaveKey('model')
            ->and($request['properties'])->not->toHaveKey('provider')
            ->and($request['properties'])->not->toHaveKey('provider_selector')
            ->and($request['properties']['model']['type'])->toBe('string')
            ->and($request['properties']['model']['minLength'])->toBe(1)
            ->and($request['required'])->not->toContain('model')
            ->and($request['properties']['model'])->not->toHaveKey('pattern')
            ->and($request['properties']['model']['not'])->toHaveKey('pattern')
            ->and($request['properties']['strict_model']['description'])->toContain('An explicit')
            ->and($llm['required'])->toContain('selectable')
            ->and($llm['properties']['selectable']['type'])->toBe('boolean')
            ->and($llm['properties']['selectable']['description'])->toContain('Technical guidance');

        foreach (['invalid_request'] as $code) {
            expect($operation['responses']['400']['content']['application/json']['examples'])->toHaveKey($code);
        }
        foreach (['invalid_model', 'unknown_model', 'model_unavailable', 'model_incompatible', 'strict_model_unavailable'] as $code) {
            expect($operation['responses']['422']['content']['application/json']['examples'])->toHaveKey($code);
        }
        foreach (['gateway_draining', 'model_catalog_unavailable'] as $code) {
            expect($operation['responses']['503']['content']['application/json']['examples'])->toHaveKey($code);
        }
    }

    expect(file_get_contents(OpenApiContractPath::resolve('docs')))
        ->toBe(file_get_contents(OpenApiContractPath::resolve('contracts')));

    $events = json_decode(file_get_contents(dirname(OpenApiContractPath::resolve('contracts')).'/events.json') ?: '', true, 512, JSON_THROW_ON_ERROR);
    expect($events['$defs']['Agent']['properties']['model']['description'])->toContain('Selected logical model id')
        ->and($events['$defs']['agent.done']['properties']['requested_model']['description'])->toContain('Selected logical root model ID')
        ->and($events['$defs']['agent.done']['properties']['model']['description'])->toContain('without inventing an observed model')
        ->and($events['$defs']['agent.done']['required'])->not->toContain('requested_model')
        ->and($events['$defs']['agent.done']['required'])->not->toContain('model');
});

it('enforces the model shape with the contract boundary pattern', function (): void {
    $whitespace = array_merge(range(0x09, 0x0D), [0x20, 0x85, 0xA0, 0x1680], range(0x2000, 0x200A), [0x2028, 0x2029, 0x202F, 0x205F, 0x3000]);

    foreach (['docs', 'contracts'] as $copy) {
        $schema = openApiDocument($copy)['components']['schemas']['ChatMessageRequest']['properties']['model'];
        $validate = static fn (mixed $value): bool => $schema['type'] === 'string'
            && is_string($value)
            && mb_strlen($value) >= $schema['minLength']
            && preg_match('~'.$schema['not']['pattern'].'~u', $value) === 0;

        foreach ([null, 7, false, [], ''] as $value) {
            expect($validate($value))->toBeFalse();
        }
        foreach ($whitespace as $point) {
            $space = mb_chr($point);
            expect($validate($space.'Vendor/模型'))->toBeFalse()
                ->and($validate('Vendor/模型'.$space))->toBeFalse()
                ->and($validate('Vendor'.$space.'/模型'))->toBeTrue();
        }
        foreach (['Vendor/模型', "a\u{feff}", "\u{feff}a", "a\u{001c}", "\u{001d}a", "a\u{001e}b", "\u{001f}a", "a\nb"] as $value) {
            expect($validate($value))->toBeTrue();
        }
    }
});

it('scopes untrimmed input to internal message preparation', function (): void {
    expect(file_get_contents(base_path('bootstrap/app.php')))
        ->toContain('api/v1/internal/chat-attachments/resolve')
        ->not->toContain('trimStrings(except: [\'model\'])');
});

it('documents managed wiki read-only projections in both contract copies', function (): void {
    foreach (['docs', 'contracts'] as $copy) {
        $document = openApiDocument($copy);
        $get = $document['paths']['/workspaces/{workspace_id}/files']['get'];
        $download = $document['paths']['/workspaces/{workspace_id}/files/download']['get'];
        $schemas = $document['components']['schemas'];

        expect($get['description'])->toContain('managed `/wiki` root')
            ->toContain('wiki_sources')
            ->toContain('partial 200');
        expect($get['responses'])->toHaveKey('409');
        expect($download['description'])->toContain('private, no-store');
        expect($download['responses']['200']['headers'])->toHaveKey('Cache-Control');
        expect($schemas['WorkspaceFile']['properties'])->toHaveKey('wiki_sources')->toHaveKey('wiki');
        expect($schemas['WorkspaceFileEntry']['properties'])->toHaveKey('wiki');
        expect($schemas['WorkspaceFileWikiSource']['additionalProperties'])->toBeFalse();
        expect($schemas['WorkspaceFileWikiEntry']['required'])->toBe(['kind', 'id', 'revision', 'status']);

        foreach (['billing', 'usage_cost', 'status_url', 'ffs_handle', 'ffs_checksum', 'storage_key', 'api_key_id', 'created_by_user_id', 'project_id', 'workspace_id'] as $internal) {
            expect($schemas['WorkspaceFileWikiSource']['properties'])->not->toHaveKey($internal);
        }
    }

    $wiki = json_decode(file_get_contents(dirname(OpenApiContractPath::resolve('contracts')).'/wiki.json') ?: '', true, 512, JSON_THROW_ON_ERROR);
    expect($wiki['$defs'])->toHaveKey('WorkspaceFileWikiSource')->toHaveKey('WorkspaceFileWikiEntry');
    expect($wiki['$defs']['WorkspaceFileWikiSource']['additionalProperties'])->toBeFalse();
    expect($wiki['$defs']['WorkspaceFileWikiEntry']['required'])->toBe(['kind', 'id', 'revision', 'status']);
    expect(file_get_contents(OpenApiContractPath::resolve('docs')))
        ->toBe(file_get_contents(OpenApiContractPath::resolve('contracts')));
});
