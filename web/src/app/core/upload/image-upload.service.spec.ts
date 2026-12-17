import { TestBed } from '@angular/core/testing';
import { Code, ConnectError, createRouterTransport } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  ImagePurpose,
  type UploadImageRequest,
  UploadService,
} from '../api/gen/buygo/v1/upload_pb';
import { TransportToken } from '../providers/transport.token';
import { ImageUploadService } from './image-upload.service';
import { ImageError, MAX_IMAGE_BYTES, needsReencode, scaledSize } from './shrink-image';

function setup() {
  const uploadImage = vi.fn<(req: UploadImageRequest) => object>(() => ({
    imageKey: 'cover/u1/k.webp',
    publicUrl: 'https://img.example/cover/u1/k.webp',
  }));
  const transport = createRouterTransport((router) => {
    router.service(UploadService, { uploadImage } as never);
  });
  TestBed.configureTestingModule({ providers: [{ provide: TransportToken, useValue: transport }] });
  return { service: TestBed.inject(ImageUploadService), uploadImage };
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

  it('sends a picture that fits as it is', async () => {
    const { service, uploadImage } = setup();
    bitmap(1200, 800);
    const file = new Blob(['picture'], { type: 'image/png' });

    const img = await service.upload(file, ImagePurpose.COVER);

    expect(img).toEqual({
      key: 'cover/u1/k.webp',
      publicUrl: 'https://img.example/cover/u1/k.webp',
    });
    const req = uploadImage.mock.calls[0][0];
    expect(req.purpose).toBe(ImagePurpose.COVER);
    expect(new TextDecoder().decode(req.image)).toBe('picture');
  });

  it("passes on the server's refusal", async () => {
    const { service, uploadImage } = setup();
    bitmap(100, 100);
    uploadImage.mockImplementation(() => {
      throw new ConnectError('今天的上傳次數已達上限', Code.ResourceExhausted);
    });
    await expect(
      service.upload(new Blob(['x'], { type: 'image/jpeg' }), ImagePurpose.COVER),
    ).rejects.toMatchObject({ code: Code.ResourceExhausted });
  });

  it('refuses a file the browser cannot read, before sending it', async () => {
    const { service, uploadImage } = setup();
    vi.stubGlobal(
      'createImageBitmap',
      vi.fn(async () => Promise.reject(new Error('bad'))),
    );
    await expect(
      service.upload(new Blob(['x'], { type: 'text/plain' }), ImagePurpose.COVER),
    ).rejects.toBeInstanceOf(ImageError);
    expect(uploadImage).not.toHaveBeenCalled();
  });

  it('redraws a large image as a JPEG at most 1600 on the long edge', async () => {
    const { service, uploadImage } = setup();
    bitmap(4000, 3000);
    const drawImage = vi.fn();
    const canvas = {
      width: 0,
      height: 0,
      getContext: () => ({ fillRect: vi.fn(), drawImage, fillStyle: '' }),
      toBlob: vi.fn((cb: (b: Blob) => void, type: string) => cb(new Blob(['redrawn'], { type }))),
    };
    const realCreate = document.createElement.bind(document);
    vi.spyOn(document, 'createElement').mockImplementation((tag: string) =>
      tag === 'canvas' ? (canvas as unknown as HTMLElement) : realCreate(tag),
    );
    try {
      await service.upload(new Blob(['x'], { type: 'image/png' }), ImagePurpose.COVER);
    } finally {
      vi.mocked(document.createElement).mockRestore();
    }
    expect([canvas.width, canvas.height]).toEqual([1600, 1200]);
    expect(drawImage).toHaveBeenCalledWith(expect.anything(), 0, 0, 1600, 1200);
    // High quality: the server compresses it once more.
    expect(canvas.toBlob).toHaveBeenCalledWith(expect.anything(), 'image/jpeg', 0.95);
    expect(new TextDecoder().decode(uploadImage.mock.calls[0][0].image)).toBe('redrawn');
  });
});
