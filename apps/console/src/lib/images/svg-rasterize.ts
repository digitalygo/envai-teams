export const MAX_SVG_BYTES = 5 * 1024 * 1024;
export const MAX_SVG_RASTER_DIMENSION = 2048;

export type SvgRasterizeFailureReason =
  | 'aborted'
  | 'size_limit'
  | 'decode_failed'
  | 'invalid_dimensions'
  | 'canvas_unavailable'
  | 'encode_failed';

export class SvgRasterizeError extends Error {
  readonly reason: SvgRasterizeFailureReason;

  constructor(reason: SvgRasterizeFailureReason) {
    super(reason);
    this.name = 'SvgRasterizeError';
    this.reason = reason;
  }
}

function bytesToBase64(bytes: Uint8Array): string {
  const chunkSize = 0x8000;
  const parts: string[] = [];
  for (let offset = 0; offset < bytes.length; offset += chunkSize) {
    const chunk = bytes.subarray(offset, offset + chunkSize);
    parts.push(String.fromCharCode(...chunk));
  }
  return btoa(parts.join(''));
}

function loadDetachedImage(dataUrl: string, signal?: AbortSignal): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(new SvgRasterizeError('aborted'));
      return;
    }

    const img = new Image();
    img.decoding = 'async';
    img.crossOrigin = 'anonymous';

    const cleanup = () => {
      img.onload = null;
      img.onerror = null;
      signal?.removeEventListener('abort', onAbort);
    };

    const onAbort = () => {
      cleanup();
      img.src = '';
      reject(new SvgRasterizeError('aborted'));
    };

    img.onload = () => {
      cleanup();
      resolve(img);
    };

    img.onerror = () => {
      cleanup();
      img.src = '';
      reject(new SvgRasterizeError('decode_failed'));
    };

    signal?.addEventListener('abort', onAbort, { once: true });
    img.src = dataUrl;
  });
}

export async function rasterizeSvgBlobToPng(blob: Blob, signal?: AbortSignal): Promise<Blob> {
  if (signal?.aborted) {
    throw new SvgRasterizeError('aborted');
  }

  if (blob.size <= 0 || blob.size > MAX_SVG_BYTES) {
    throw new SvgRasterizeError('size_limit');
  }

  const buffer = await blob.arrayBuffer();
  if (signal?.aborted) {
    throw new SvgRasterizeError('aborted');
  }

  if (buffer.byteLength <= 0 || buffer.byteLength > MAX_SVG_BYTES) {
    throw new SvgRasterizeError('size_limit');
  }

  const base64 = bytesToBase64(new Uint8Array(buffer));
  const dataUrl = `data:image/svg+xml;base64,${base64}`;
  const img = await loadDetachedImage(dataUrl, signal);

  try {
    if (signal?.aborted) {
      throw new SvgRasterizeError('aborted');
    }

    const srcWidth = img.naturalWidth;
    const srcHeight = img.naturalHeight;
    if (
      !Number.isFinite(srcWidth) ||
      !Number.isFinite(srcHeight) ||
      srcWidth <= 0 ||
      srcHeight <= 0
    ) {
      throw new SvgRasterizeError('invalid_dimensions');
    }

    const scale = Math.min(1, MAX_SVG_RASTER_DIMENSION / Math.max(srcWidth, srcHeight));
    const targetWidth = Math.max(1, Math.round(srcWidth * scale));
    const targetHeight = Math.max(1, Math.round(srcHeight * scale));

    const canvas = document.createElement('canvas');
    canvas.width = targetWidth;
    canvas.height = targetHeight;
    const ctx = canvas.getContext('2d');
    if (ctx === null) {
      throw new SvgRasterizeError('canvas_unavailable');
    }

    ctx.drawImage(img, 0, 0, targetWidth, targetHeight);

    const pngBlob = await new Promise<Blob | null>((resolve) => {
      canvas.toBlob((result) => resolve(result), 'image/png');
    });

    if (signal?.aborted) {
      throw new SvgRasterizeError('aborted');
    }

    if (pngBlob === null || pngBlob.type !== 'image/png' || pngBlob.size <= 0) {
      throw new SvgRasterizeError('encode_failed');
    }

    return pngBlob;
  } finally {
    img.src = '';
  }
}
