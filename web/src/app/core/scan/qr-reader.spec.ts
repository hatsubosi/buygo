import { DOCUMENT } from '@angular/common';
import { TestBed } from '@angular/core/testing';
import { create as createQr } from 'qrcode';
import { describe, expect, it, vi } from 'vitest';
import { FRAME_SIDE, loadDecoders, QR_DECODERS, QrReader, type Frame } from './qr-reader';

const video = (width: number, height: number) =>
  ({ videoWidth: width, videoHeight: height }) as HTMLVideoElement;

/** A canvas that remembers what size it was asked to read. */
function fakeCanvases() {
  const sizes: [number, number][] = [];
  const createElement = () => {
    const canvas = {
      width: 0,
      height: 0,
      getContext: () => ({
        drawImage: vi.fn(),
        getImageData: (_x: number, _y: number, width: number, height: number): Frame => {
          sizes.push([width, height]);
          return { data: new Uint8ClampedArray(4), width, height };
        },
      }),
    };
    return canvas;
  };
  return { createElement, sizes };
}

function setup(options: { detector?: unknown; first?: string | null; second?: string | null }) {
  const canvases = fakeCanvases();
  const first = vi.fn<(frame: Frame) => string | null>().mockReturnValue(options.first ?? null);
  const second = vi.fn<(frame: Frame) => string | null>().mockReturnValue(options.second ?? null);
  const load = vi.fn().mockResolvedValue({ first, second });
  TestBed.configureTestingModule({
    providers: [
      {
        provide: DOCUMENT,
        useValue: {
          defaultView: { BarcodeDetector: options.detector },
          createElement: canvases.createElement,
        },
      },
      { provide: QR_DECODERS, useValue: load },
    ],
  });
  return { reader: TestBed.inject(QrReader), load, first, second, sizes: canvases.sizes };
}

/** A BarcodeDetector that knows the given formats and finds the given codes. */
function detector(formats: string[], found: { rawValue: string }[] = []) {
  const made: unknown[] = [];
  class Fake {
    static getSupportedFormats = vi.fn().mockResolvedValue(formats);
    readonly detect = vi.fn().mockResolvedValue(found);
    constructor(options: unknown) {
      made.push(options);
    }
  }
  return { Fake, made };
}

describe('QrReader', () => {
  it("uses the browser's own detector where it reads QR, and fetches nothing", async () => {
    const { Fake, made } = detector(['ean_13', 'qr_code'], [{ rawValue: 'https://x/checkin/a' }]);
    const { reader, load } = setup({ detector: Fake });
    const read = await reader.load();
    await expect(read(video(640, 480))).resolves.toBe('https://x/checkin/a');
    expect(made).toEqual([{ formats: ['qr_code'] }]);
    expect(load).not.toHaveBeenCalled();
  });

  it('is null when the detector sees no code', async () => {
    const { reader } = setup({ detector: detector(['qr_code']).Fake });
    await expect((await reader.load())(video(640, 480))).resolves.toBeNull();
  });

  it('fetches the shipped decoders where there is no detector, or none for QR', async () => {
    const none = setup({ first: 'a' });
    await expect((await none.reader.load())(video(640, 480))).resolves.toBe('a');
    expect(none.load).toHaveBeenCalledTimes(1);
    TestBed.resetTestingModule();
    const other = setup({ detector: detector(['ean_13']).Fake, first: 'b' });
    await expect((await other.reader.load())(video(640, 480))).resolves.toBe('b');
    TestBed.resetTestingModule();
    class Broken {
      static getSupportedFormats = vi.fn().mockRejectedValue(new Error('no service'));
    }
    const broken = setup({ detector: Broken, first: 'c' });
    await expect((await broken.reader.load())(video(640, 480))).resolves.toBe('c');
  });

  it('gives a frame to the second decoder, at half the size, only when the first found nothing', async () => {
    const hit = setup({ first: 'first', second: 'second' });
    await expect((await hit.reader.load())(video(640, 480))).resolves.toBe('first');
    expect(hit.second).not.toHaveBeenCalled();
    expect(hit.sizes).toEqual([[640, 480]]);
    TestBed.resetTestingModule();
    const miss = setup({ second: 'second' });
    await expect((await miss.reader.load())(video(640, 480))).resolves.toBe('second');
    expect(miss.sizes).toEqual([
      [640, 480],
      [320, 240],
    ]);
    TestBed.resetTestingModule();
    const nothing = setup({});
    await expect((await nothing.reader.load())(video(640, 480))).resolves.toBeNull();
  });

  it('shrinks a large picture, and waits for the camera to deliver one', async () => {
    const { reader, first, sizes } = setup({});
    const read = await reader.load();
    await read(video(1920, 1080));
    expect(sizes[0]).toEqual([FRAME_SIDE, 720]);
    expect(sizes[1]).toEqual([FRAME_SIDE / 2, 360]);
    first.mockClear();
    await expect(read(video(0, 0))).resolves.toBeNull();
    expect(first).not.toHaveBeenCalled();
  });
});

/** A sharp picture of a QR, black on white, 8px a module with a quiet zone, on a grey ground. */
function picture(text: string): Frame {
  const qr = createQr(text, { errorCorrectionLevel: 'M' });
  const size = qr.modules.size;
  const scale = 8;
  const side = (size + 8) * scale;
  const width = side + 160;
  const height = side + 120;
  const data = new Uint8ClampedArray(width * height * 4);
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const u = Math.floor((x - 80) / scale);
      const v = Math.floor((y - 60) / scale);
      let value = 120;
      if (u >= 0 && v >= 0 && u < size + 8 && v < size + 8) {
        const mx = u - 4;
        const my = v - 4;
        const dark =
          mx >= 0 && my >= 0 && mx < size && my < size && qr.modules.data[my * size + mx] === 1;
        value = dark ? 0 : 255;
      }
      const at = (y * width + x) * 4;
      data[at] = data[at + 1] = data[at + 2] = value;
      data[at + 3] = 255;
    }
  }
  return { data, width, height };
}

describe('the shipped decoders', () => {
  it('both read a 報到 QR, and both say null to a frame without one', async () => {
    const { first, second } = await loadDecoders();
    const text = 'https://buygo.example/checkin/3f9c2a7e-5b1d-4c8e-9a67-0d2f4b6c8e10';
    const frame = picture(text);
    expect(first(frame)).toBe(text);
    expect(second(frame)).toBe(text);
    const blank: Frame = {
      data: new Uint8ClampedArray(200 * 200 * 4).fill(128),
      width: 200,
      height: 200,
    };
    expect(first(blank)).toBeNull();
    expect(second(blank)).toBeNull();
  });
});
