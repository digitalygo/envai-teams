import { act, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ImageArtifactPreview } from '@/components/images/image-artifact-preview';
import { fetchArtifactBlob } from '@/lib/images/service';
import {
  MAX_SVG_BYTES,
  MAX_SVG_RASTER_DIMENSION,
  rasterizeSvgBlobToPng,
  SvgRasterizeError,
} from '@/lib/images/svg-rasterize';
import { renderWithProviders } from './helpers';

vi.mock('@/lib/images/service', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/images/service')>()),
  fetchArtifactBlob: vi.fn(),
}));

const fetchArtifactBlobMock = vi.mocked(fetchArtifactBlob);

const benignSvg =
  '<svg xmlns="http://www.w3.org/2000/svg" width="120" height="60" viewBox="0 0 120 60"><rect width="120" height="60" fill="#0ea5e9"/></svg>';
const svgWithEmbeddedMarkup =
  '<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" onload="void 0"><script>void 0</script><circle cx="50" cy="50" r="40"/></svg>';

describe('SVG preview rasterization security', () => {
  const originalImage = globalThis.Image;
  const originalCreateObjectURL = URL.createObjectURL;
  const originalRevokeObjectURL = URL.revokeObjectURL;
  const originalGetContext = HTMLCanvasElement.prototype.getContext;
  const originalToBlob = HTMLCanvasElement.prototype.toBlob;

  let imageConfig: {
    width: number;
    height: number;
    shouldError: boolean;
    deferLoad: boolean;
    capturedSrcs: string[];
    attachedToDom: boolean[];
  };
  let pendingLoads: Array<() => void>;
  let canvasDrawCalls: Array<{ width: number; height: number }>;
  let createdBlobs: Blob[];

  beforeEach(() => {
    vi.clearAllMocks();
    imageConfig = {
      width: 120,
      height: 60,
      shouldError: false,
      deferLoad: false,
      capturedSrcs: [],
      attachedToDom: [],
    };
    pendingLoads = [];
    canvasDrawCalls = [];
    createdBlobs = [];

    URL.createObjectURL = vi.fn((obj: Blob | MediaSource) => {
      if (obj instanceof Blob) {
        createdBlobs.push(obj);
      }
      return `blob:https://console.envai.test/mock-${createdBlobs.length}`;
    });
    URL.revokeObjectURL = vi.fn();

    class MockImage {
      decoding = '';
      crossOrigin: string | null = null;
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      isConnected = false;
      private _src = '';

      get naturalWidth() {
        return imageConfig.width;
      }

      get naturalHeight() {
        return imageConfig.height;
      }

      get src() {
        return this._src;
      }

      set src(value: string) {
        this._src = value;
        if (value === '') {
          return;
        }
        imageConfig.capturedSrcs.push(value);
        imageConfig.attachedToDom.push(this.isConnected);
        const completeLoad = () => {
          if (imageConfig.shouldError) {
            this.onerror?.();
          } else {
            this.onload?.();
          }
        };
        if (imageConfig.deferLoad) {
          pendingLoads.push(completeLoad);
          return;
        }
        queueMicrotask(completeLoad);
      }
    }

    globalThis.Image = MockImage as unknown as typeof Image;

    HTMLCanvasElement.prototype.getContext = vi.fn(() => {
      return {
        drawImage: vi.fn((_img: unknown, _x: number, _y: number, w: number, h: number) => {
          canvasDrawCalls.push({ width: w, height: h });
        }),
      } as unknown as CanvasRenderingContext2D;
    }) as unknown as typeof HTMLCanvasElement.prototype.getContext;

    HTMLCanvasElement.prototype.toBlob = vi.fn(function (
      this: HTMLCanvasElement,
      callback: BlobCallback,
      type?: string,
    ) {
      callback(new Blob(['png-raster-bytes'], { type: type ?? 'image/png' }));
    });
  });

  afterEach(() => {
    vi.useRealTimers();
    globalThis.Image = originalImage;
    URL.createObjectURL = originalCreateObjectURL;
    URL.revokeObjectURL = originalRevokeObjectURL;
    HTMLCanvasElement.prototype.getContext = originalGetContext;
    HTMLCanvasElement.prototype.toBlob = originalToBlob;
  });

  it('rasterizes benign SVG via opaque data URL in a detached image to a PNG blob without SVG blob URLs or DOM injection', async () => {
    const svgBlob = new Blob([benignSvg], { type: 'image/svg+xml' });
    fetchArtifactBlobMock.mockResolvedValue({
      blob: svgBlob,
      mimeType: 'image/svg+xml',
    });

    const futureExpiry = new Date(Date.now() + 60 * 60 * 1000).toISOString();
    renderWithProviders(
      <ImageArtifactPreview
        generationId="igr_svg_1"
        status="succeeded"
        expiresAt={futureExpiry}
        files={[
          {
            artifact_id: 'art_svg_1',
            mime_type: 'image/svg+xml',
            size: benignSvg.length,
            download_url:
              '/api/v1/artifacts/download?generation=igr_svg_1&artifact=art_svg_1&signature=sig_1',
          },
        ]}
        statusLoading={false}
        statusError={null}
        scopeKey="cmp_1:prj_1"
        expired={false}
      />,
    );

    const img = (await screen.findByAltText(
      'Immagine generata 1 per igr_svg_1',
    )) as HTMLImageElement;

    expect(img.src).toBe('blob:https://console.envai.test/mock-1');
    expect(createdBlobs).toHaveLength(1);
    expect(createdBlobs[0]?.type).toBe('image/png');
    expect(createdBlobs.some((b) => b.type.includes('svg'))).toBe(false);

    expect(imageConfig.capturedSrcs).toHaveLength(1);
    expect(imageConfig.capturedSrcs[0]).toMatch(/^data:image\/svg\+xml;base64,/);
    expect(imageConfig.attachedToDom).toEqual([false]);

    expect(document.querySelector('svg')).toBeNull();
    expect(document.querySelector('script')).toBeNull();
  });

  it('never exposes provider SVG markup in DOM or SVG blob URL even when SVG contains markup tags', async () => {
    const svgBlob = new Blob([svgWithEmbeddedMarkup], { type: 'image/svg+xml' });
    fetchArtifactBlobMock.mockResolvedValue({
      blob: svgBlob,
      mimeType: 'image/svg+xml',
    });

    const futureExpiry = new Date(Date.now() + 60 * 60 * 1000).toISOString();
    renderWithProviders(
      <ImageArtifactPreview
        generationId="igr_svg_2"
        status="succeeded"
        expiresAt={futureExpiry}
        files={[
          {
            artifact_id: 'art_svg_2',
            mime_type: 'image/svg+xml',
            size: svgWithEmbeddedMarkup.length,
            download_url:
              '/api/v1/artifacts/download?generation=igr_svg_2&artifact=art_svg_2&signature=sig_2',
          },
        ]}
        statusLoading={false}
        statusError={null}
        scopeKey="cmp_1:prj_1"
        expired={false}
      />,
    );

    await screen.findByAltText('Immagine generata 1 per igr_svg_2');
    expect(createdBlobs).toHaveLength(1);
    expect(createdBlobs[0]?.type).toBe('image/png');
    expect(document.querySelector('svg')).toBeNull();
    expect(document.querySelector('script')).toBeNull();
  });

  it('bounds rasterized canvas dimensions to MAX_SVG_RASTER_DIMENSION', async () => {
    imageConfig.width = 4096;
    imageConfig.height = 2048;

    const svgBlob = new Blob([benignSvg], { type: 'image/svg+xml' });
    const pngBlob = await rasterizeSvgBlobToPng(svgBlob);

    expect(pngBlob.type).toBe('image/png');
    expect(canvasDrawCalls).toEqual([
      { width: MAX_SVG_RASTER_DIMENSION, height: MAX_SVG_RASTER_DIMENSION / 2 },
    ]);
  });

  it('rejects oversized SVG payloads and falls back to unavailable state in preview', async () => {
    const oversized = new Blob([new Uint8Array(MAX_SVG_BYTES + 1)], { type: 'image/svg+xml' });
    await expect(rasterizeSvgBlobToPng(oversized)).rejects.toBeInstanceOf(SvgRasterizeError);

    fetchArtifactBlobMock.mockResolvedValue({
      blob: oversized,
      mimeType: 'image/svg+xml',
    });

    const futureExpiry = new Date(Date.now() + 60 * 60 * 1000).toISOString();
    renderWithProviders(
      <ImageArtifactPreview
        generationId="igr_svg_big"
        status="succeeded"
        expiresAt={futureExpiry}
        files={[
          {
            artifact_id: 'art_svg_big',
            mime_type: 'image/svg+xml',
            size: MAX_SVG_BYTES + 1,
            download_url:
              '/api/v1/artifacts/download?generation=igr_svg_big&artifact=art_svg_big&signature=sig_big',
          },
        ]}
        statusLoading={false}
        statusError={null}
        scopeKey="cmp_1:prj_1"
        expired={false}
      />,
    );

    await screen.findByText('Anteprima non disponibile');
    expect(createdBlobs).toHaveLength(0);
  });

  it('falls back to unavailable state when SVG image decode fails or has zero dimensions', async () => {
    imageConfig.shouldError = true;
    const svgBlob = new Blob(['<svg>broken</svg>'], { type: 'image/svg+xml' });

    fetchArtifactBlobMock.mockResolvedValue({
      blob: svgBlob,
      mimeType: 'image/svg+xml',
    });

    const futureExpiry = new Date(Date.now() + 60 * 60 * 1000).toISOString();
    renderWithProviders(
      <ImageArtifactPreview
        generationId="igr_svg_bad"
        status="succeeded"
        expiresAt={futureExpiry}
        files={[
          {
            artifact_id: 'art_svg_bad',
            mime_type: 'image/svg+xml',
            size: 18,
            download_url:
              '/api/v1/artifacts/download?generation=igr_svg_bad&artifact=art_svg_bad&signature=sig_bad',
          },
        ]}
        statusLoading={false}
        statusError={null}
        scopeKey="cmp_1:prj_1"
        expired={false}
      />,
    );

    await screen.findByText('Anteprima non disponibile');
    await waitFor(() => {
      expect(createdBlobs).toHaveLength(0);
    });

    imageConfig.shouldError = false;
    imageConfig.width = 0;
    imageConfig.height = 0;
    await expect(rasterizeSvgBlobToPng(svgBlob)).rejects.toMatchObject({
      reason: 'invalid_dimensions',
    });
  });

  it('refuses a PNG artifact whose fetch completes after expiry and never creates an object URL', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: false });
    vi.setSystemTime(new Date('2026-11-23T10:00:00.000Z'));
    let resolveFetch: ((value: { blob: Blob; mimeType: string }) => void) | null = null;
    fetchArtifactBlobMock.mockImplementationOnce(
      () =>
        new Promise<{ blob: Blob; mimeType: string }>((resolve) => {
          resolveFetch = resolve;
        }),
    );

    renderWithProviders(
      <ImageArtifactPreview
        generationId="igr_late_fetch"
        status="succeeded"
        expiresAt="2026-11-23T10:00:00.500Z"
        files={[
          {
            artifact_id: 'art_late_fetch',
            mime_type: 'image/png',
            size: 3,
            download_url:
              '/api/v1/artifacts/download?generation=igr_late_fetch&artifact=art_late_fetch&signature=sig_late',
          },
        ]}
        statusLoading={false}
        statusError={null}
        scopeKey="cmp_1:prj_1"
        expired={false}
      />,
    );
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(resolveFetch).not.toBeNull();

    vi.setSystemTime(new Date('2026-11-23T10:00:01.000Z'));
    await act(async () => {
      resolveFetch?.({
        blob: new Blob(['png'], { type: 'image/png' }),
        mimeType: 'image/png',
      });
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });

    expect(screen.getByText('Immagine non più disponibile')).toBeInTheDocument();
    expect(document.querySelector('img')).toBeNull();
    expect(URL.createObjectURL).not.toHaveBeenCalled();
  });

  it('revokes an unpublished object URL when a later artifact fetch completes after expiry', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: false });
    vi.setSystemTime(new Date('2026-11-23T10:00:00.000Z'));
    let resolveSecondFetch: ((value: { blob: Blob; mimeType: string }) => void) | null = null;
    fetchArtifactBlobMock
      .mockResolvedValueOnce({
        blob: new Blob(['png-one'], { type: 'image/png' }),
        mimeType: 'image/png',
      })
      .mockImplementationOnce(
        () =>
          new Promise<{ blob: Blob; mimeType: string }>((resolve) => {
            resolveSecondFetch = resolve;
          }),
      );

    renderWithProviders(
      <ImageArtifactPreview
        generationId="igr_late_second"
        status="succeeded"
        expiresAt="2026-11-23T10:00:00.500Z"
        files={[
          {
            artifact_id: 'art_first',
            mime_type: 'image/png',
            size: 7,
            download_url:
              '/api/v1/artifacts/download?generation=igr_late_second&artifact=art_first&signature=sig_first',
          },
          {
            artifact_id: 'art_second',
            mime_type: 'image/png',
            size: 7,
            download_url:
              '/api/v1/artifacts/download?generation=igr_late_second&artifact=art_second&signature=sig_second',
          },
        ]}
        statusLoading={false}
        statusError={null}
        scopeKey="cmp_1:prj_1"
        expired={false}
      />,
    );
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(createdBlobs).toHaveLength(1);
    expect(resolveSecondFetch).not.toBeNull();

    vi.setSystemTime(new Date('2026-11-23T10:00:01.000Z'));
    await act(async () => {
      resolveSecondFetch?.({
        blob: new Blob(['png-two'], { type: 'image/png' }),
        mimeType: 'image/png',
      });
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });

    expect(screen.getByText('Immagine non più disponibile')).toBeInTheDocument();
    expect(document.querySelector('img')).toBeNull();
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:https://console.envai.test/mock-1');
  });

  it('refuses a benign SVG whose decode completes after expiry without publishing a rasterized preview', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: false });
    vi.setSystemTime(new Date('2026-11-23T10:00:00.000Z'));
    imageConfig.deferLoad = true;
    fetchArtifactBlobMock.mockResolvedValue({
      blob: new Blob([benignSvg], { type: 'image/svg+xml' }),
      mimeType: 'image/svg+xml',
    });

    renderWithProviders(
      <ImageArtifactPreview
        generationId="igr_late_decode"
        status="succeeded"
        expiresAt="2026-11-23T10:00:00.500Z"
        files={[
          {
            artifact_id: 'art_late_decode',
            mime_type: 'image/svg+xml',
            size: benignSvg.length,
            download_url:
              '/api/v1/artifacts/download?generation=igr_late_decode&artifact=art_late_decode&signature=sig_decode',
          },
        ]}
        statusLoading={false}
        statusError={null}
        scopeKey="cmp_1:prj_1"
        expired={false}
      />,
    );
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(imageConfig.capturedSrcs).toHaveLength(1);
    expect(pendingLoads).toHaveLength(1);

    vi.setSystemTime(new Date('2026-11-23T10:00:01.000Z'));
    await act(async () => {
      const loads = [...pendingLoads];
      pendingLoads.length = 0;
      for (const completeLoad of loads) {
        completeLoad();
      }
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });

    expect(screen.getByText('Immagine non più disponibile')).toBeInTheDocument();
    expect(document.querySelector('img')).toBeNull();
    expect(URL.createObjectURL).not.toHaveBeenCalled();
    expect(document.querySelector('svg rect')).toBeNull();
    expect(document.querySelector('script')).toBeNull();
  });
});
