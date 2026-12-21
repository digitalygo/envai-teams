<?php

declare(strict_types=1);

use Illuminate\Support\Env;

$serviceToken = env('CHAT_ATTACHMENTS_SERVICE_TOKEN');
$disk = env('CHAT_ATTACHMENTS_DISK', 's3');
$dependenciesConfigured = trim((string) $serviceToken) !== ''
    && ($disk !== 's3' || trim((string) env('AWS_BUCKET')) !== '');

$enabled = trim((string) Env::getRepository()->get('CHAT_ATTACHMENTS_ENABLED'));

return [
    'enabled' => $enabled === '' ? $dependenciesConfigured : $enabled === 'true',
    'protected_text_enabled' => (bool) env('CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED', false),
    'protected_ocr_enabled' => (bool) env('CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED', false),
    'direct_text_enabled' => in_array(env('CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED', false), [true, 'true'], true),
    'max_protected_bytes' => (int) env('CHAT_ATTACHMENTS_MAX_PROTECTED_BYTES', 5242880),
    'max_protected_total_bytes' => (int) env('CHAT_ATTACHMENTS_MAX_PROTECTED_TOTAL_BYTES', 8388608),
    'max_protected_pages' => (int) env('CHAT_ATTACHMENTS_MAX_PROTECTED_PAGES', 200),
    'max_protected_extracted_bytes' => (int) env('CHAT_ATTACHMENTS_MAX_PROTECTED_EXTRACTED_BYTES', 16777216),
    'disk' => $disk,
    'max_upload_bytes' => (int) env('CHAT_ATTACHMENTS_MAX_UPLOAD_BYTES', 1000000000),
    'max_attachments' => min(10, max(1, (int) env('CHAT_ATTACHMENTS_MAX_COUNT', 10))),
    'max_context_bytes' => (int) env('CHAT_ATTACHMENTS_MAX_CONTEXT_BYTES', 196608),
    'max_derived_bytes' => (int) env('CHAT_ATTACHMENTS_MAX_DERIVED_BYTES', 67108864),
    'max_original_bytes' => (int) env('CHAT_ATTACHMENTS_MAX_ORIGINAL_BYTES', 20971520),
    'max_total_original_bytes' => (int) env('CHAT_ATTACHMENTS_MAX_TOTAL_ORIGINAL_BYTES', 25165824),
    'draft_retention_hours' => (int) env('CHAT_ATTACHMENTS_DRAFT_RETENTION_HOURS', 24),
    'retention_days' => (int) env('CHAT_ATTACHMENTS_RETENTION_DAYS', 14),
    'snapshot_claim_seconds' => 600,
    'spreadsheet_pdf_python' => env('CHAT_ATTACHMENTS_SPREADSHEET_PDF_PYTHON', '/usr/bin/python3'),
    'docx_pdf_url' => env('CHAT_ATTACHMENTS_DOCX_PDF_URL', ''),
    'docx_pdf_timeout_seconds' => (int) env('CHAT_ATTACHMENTS_DOCX_PDF_TIMEOUT_SECONDS', 120),
    'docx_pdf_max_input_bytes' => (int) env('CHAT_ATTACHMENTS_DOCX_PDF_MAX_INPUT_BYTES', 5242880),
    'docx_pdf_max_output_bytes' => (int) env('CHAT_ATTACHMENTS_DOCX_PDF_MAX_OUTPUT_BYTES', 67108864),
    'protected_ocr_work_claim_seconds' => (int) env('CHAT_PROTECTED_OCR_WORK_CLAIM_SECONDS', 300),
    'protected_ocr_provider_url_seconds' => (int) env('CHAT_PROTECTED_OCR_PROVIDER_URL_SECONDS', 900),
    'service_token' => $serviceToken,
];
