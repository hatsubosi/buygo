import { TestBed } from '@angular/core/testing';
import { createRouterTransport } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  type CreateImageUploadRequest,
  ImagePurpose,
  UploadService,
} from '../api/gen/buygo/v1/upload_pb';
import { TransportToken } from '../providers/transport.token';
import { ImageUploadService } from './image-upload.service';
import { ImageError, MAX_IMAGE_BYTES, needsReencode, scaledSize } from './shrink-image';

function setup() {
  const createImageUpload = vi.fn<(req: CreateImageUploadRequest) => object>(() => ({
    uploadUrl: 'https://storage.example/put?sig=1',
    imageKey: 'cover/u1/k.jpg',
    publicUrl: 'https://img.example/cover/u1/k.jpg',
  }));
  const transport = createRouterTransport((router) => {
    router.service(UploadService, { createImageUpload } as never);
  });
  TestBed.configureTestingModule({ providers: [{ provide: TransportToken, useValue: transport }] });
  return { service: TestBed.inject(ImageUploadService), createImageUpload };
}

/** A decoded image of this size, without a real decoder. */
function bitmap(width: number, height: number) {
  vi.stubGlobal(
    'createImageBitmap',
    vi.fn(async () => ({ width, height, close: vi.fn() })),
  );
}

describe('shrinkImage sizes', () => {
  it('keeps the aspect and puts the long edge at 1600', () => {
    expect(scaledSize(4000, 3000)).toEqual({ width: 1600, height: 1200 });
    expect(scaledSize(1000, 5000)).toEqual({ width: 320, height: 1600 });
    expect(scaledSize(1600, 900)).toEqual({ width: 1600, height: 900 });
  });

  it('lets a small JPEG, PNG or WebP through and redraws anything else', () => {
    expect(needsReencode('image/jpeg', 1000, 1600, 1200)).toBe(false);
    expect(needsReencode('image/webp', MAX_IMAGE_BYTES, 800, 800)).toBe(false);
    expect(needsReencode('image/png', MAX_IMAGE_BYTES + 1, 800, 800)).toBe(true);
    expect(needsReencode('image/jpeg', 1000, 1601, 100)).toBe(true);
    expect(needsReencode('image/heic', 1000, 800, 800)).toBe(true);
  });
});

describe('ImageUploadService', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('asks for a URL with the type and size, then PUTs with If-None-Match', async () => {
    const { service, createImageUpload } = setup();
    bitmap(1200, 800);
    const fetchMock = vi.fn(async () => new Response(null, { status: 200 }));
    vi.stubGlobal('fetch', fetchMock);
    const file = new Blob(['x'.repeat(10)], { type: 'image/png' });

    const img = await service.upload(file, ImagePurpose.COVER);

    expect(img).toEqual({ key: 'cover/u1/k.jpg', publicUrl: 'https://img.example/cover/u1/k.jpg' });
    const req = createImageUpload.mock.calls[0][0];
    expect([req.purpose, req.contentType, req.sizeBytes]).toEqual([
      ImagePurpose.COVER,
      'image/png',
      10n,
    ]);
    expect(fetchMock).toHaveBeenCalledWith('https://storage.example/put?sig=1', {
      method: 'PUT',
      headers: { 'Content-Type': 'image/png', 'If-None-Match': '*' },
      body: file,
    });
  });

  it('says so when storage refuses the PUT or cannot be reached', async () => {
    const { service } = setup();
    bitmap(100, 100);
    const file = new Blob(['x'], { type: 'image/jpeg' });
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response(null, { status: 403 })),
    );
    await expect(service.upload(file, ImagePurpose.COVER)).rejects.toThrow(
      '圖片上傳失敗，請再試一次',
    );
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => Promise.reject(new TypeError('offline'))),
    );
    await expect(service.upload(file, ImagePurpose.COVER)).rejects.toThrow('連不上圖片儲存服務');
  });

  it('refuses a file the browser cannot read, before asking for a URL', async () => {
    const { service, createImageUpload } = setup();
    vi.stubGlobal(
      'createImageBitmap',
      vi.fn(async () => Promise.reject(new Error('bad'))),
    );
    await expect(
      service.upload(new Blob(['x'], { type: 'text/plain' }), ImagePurpose.COVER),
    ).rejects.toBeInstanceOf(ImageError);
    expect(createImageUpload).not.toHaveBeenCalled();
  });

  it('redraws a large image as a JPEG at most 1600 on the long edge', async () => {
    const { service, createImageUpload } = setup();
    bitmap(4000, 3000);
    const drawImage = vi.fn();
    const canvas = {
      width: 0,
      height: 0,
      getContext: () => ({ fillRect: vi.fn(), drawImage, fillStyle: '' }),
      toBlob: (cb: (b: Blob) => void, type: string) => cb(new Blob(['y'.repeat(20)], { type })),
    };
    const realCreate = document.createElement.bind(document);
    vi.spyOn(document, 'createElement').mockImplementation((tag: string) =>
      tag === 'canvas' ? (canvas as unknown as HTMLElement) : realCreate(tag),
    );
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response(null, { status: 200 })),
    );
    try {
      await service.upload(new Blob(['x'], { type: 'image/png' }), ImagePurpose.COVER);
    } finally {
      vi.mocked(document.createElement).mockRestore();
    }
    expect([canvas.width, canvas.height]).toEqual([1600, 1200]);
    expect(drawImage).toHaveBeenCalledWith(expect.anything(), 0, 0, 1600, 1200);
    const req = createImageUpload.mock.calls[0][0];
    expect([req.contentType, req.sizeBytes]).toEqual(['image/jpeg', 20n]);
  });
});
