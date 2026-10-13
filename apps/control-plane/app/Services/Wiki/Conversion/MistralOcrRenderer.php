<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

final class MistralOcrRenderer
{
    public function convert(array $response): ConvertedDocument
    {
        $pages = $response['pages'] ?? null;
        $usage = $response['usage_info'] ?? [];
        if (! is_array($pages) || $pages === [] || ! is_array($usage)) {
            throw new ConversionException('invalid_ocr_response');
        }
        $reportedCount = $usage['pages_processed'] ?? null;
        if (! is_int($reportedCount) || $reportedCount !== count($pages)) {
            throw new ConversionException('incomplete_ocr_pages');
        }
        usort($pages, fn (array $left, array $right) => ($left['index'] ?? -1) <=> ($right['index'] ?? -1));
        $firstIndex = $pages[0]['index'] ?? null;
        if (! in_array($firstIndex, [0, 1], true)) {
            throw new ConversionException('incomplete_ocr_pages');
        }
        $path = TemporaryDocument::create();
        $output = fopen($path, 'wb');
        $imageCount = 0;
        try {
            foreach ($pages as $ordinal => $page) {
                if (($page['index'] ?? null) !== $firstIndex + $ordinal || ! is_string($page['markdown'] ?? null)) {
                    throw new ConversionException('incomplete_ocr_pages');
                }
                $markdown = $page['markdown'];
                foreach ($page['images'] ?? [] as $image) {
                    $id = $image['id'] ?? null;
                    $encoded = $image['image_base64'] ?? null;
                    if (! is_string($id) || ! is_string($encoded) || $id === '' || $encoded === '') {
                        throw new ConversionException('ocr_image_asset_missing');
                    }
                    if (! str_starts_with($encoded, 'data:image/')) {
                        $mime = match (strtolower(pathinfo($id, PATHINFO_EXTENSION))) {
                            'png' => 'image/png', 'jpg', 'jpeg' => 'image/jpeg', 'webp' => 'image/webp', default => null,
                        };
                        if ($mime === null || base64_decode($encoded, true) === false) {
                            throw new ConversionException('invalid_ocr_image_asset');
                        }
                        $encoded = 'data:'.$mime.';base64,'.$encoded;
                    } elseif (preg_match('/^data:image\/(png|jpeg|webp);base64,([A-Za-z0-9+\/=]+)$/D', $encoded, $matches) !== 1 || base64_decode($matches[2], true) === false) {
                        throw new ConversionException('invalid_ocr_image_asset');
                    }
                    $markdown = str_replace(']('.$id.')', ']('.$encoded.')', $markdown);
                    $imageCount++;
                }
                if (preg_match('/!\[[^\]]*\]\((?!data:image\/)[^)]+\)/', $markdown) === 1) {
                    throw new ConversionException('ocr_image_asset_unresolved');
                }
                if ($ordinal > 0) {
                    TemporaryDocument::write($output, "\n\n");
                }
                TemporaryDocument::write($output, $markdown);
            }
        } catch (\Throwable $exception) {
            unlink($path);
            throw $exception;
        } finally {
            fclose($output);
        }

        return new ConvertedDocument($path, ['converter' => 'mistral_ocr', 'version' => '1', 'complete' => true, 'requested_model' => 'mistral-ocr-latest', 'resolved_model' => $response['model'] ?? null, 'pages' => count($pages), 'images_embedded' => $imageCount, 'image_policy' => 'embedded_data_uri', 'first_page_index' => $firstIndex], array_intersect_key($usage, array_flip(['pages_processed', 'doc_size_bytes'])));
    }
}
