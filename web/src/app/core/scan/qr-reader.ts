import { DOCUMENT } from '@angular/common';
import { Injectable, InjectionToken, inject } from '@angular/core';

/** Reads the QR in what a video shows right now: its text, or null when it sees none. */
export type QrRead = (video: HTMLVideoElement) => Promise<string | null>;

/** One frame as pixels (RGBA), the shape a canvas gives. */
export interface Frame {
  data: Uint8ClampedArray;
  width: number;
  height: number;
}

/** Finds a QR in one frame: its text, or null. */
export type FrameDecoder = (frame: Frame) => string | null;

/**
 * The longest side of the frame given to the first decoder; the second gets
 * half of it. A phone camera gives up to 1920: more than a code on a screen
 * at arm's length needs, and every pixel is read on the page's own thread.
 */
export const FRAME_SIDE = 1280;

/**
 * The two decoders shipped for browsers without one of their own (every
 * iPhone, Firefox, Chrome on Windows and Linux). Both are plain JavaScript:
 * the site's CSP allows neither WebAssembly nor a blob worker.
 * `qr` is small and quick, and reads small, blurred or noisy codes well, but
 * misses many that lean back a little; `jsqr` reads those, slowly, so it only
 * gets the frames the first one gave up on, at half the size
 * (docs/decisions.md 103 has the numbers).
 */
export async function loadDecoders(): Promise<{ first: FrameDecoder; second: FrameDecoder }> {
  const [{ default: decodeQR }, { default: jsQR }] = await Promise.all([
    import('qr/decode.js'),
    import('jsqr'),
  ]);
  return {
    first: (frame) => {
      try {
        return decodeQR(frame) || null;
      } catch {
        // It throws when the frame holds no code.
        return null;
      }
    },
    // The 報到 QR is always black on white, so the inverted pass is skipped.
    second: (frame) =>
      jsQR(frame.data, frame.width, frame.height, { inversionAttempts: 'dontInvert' })?.data ||
      null,
  };
}

export const QR_DECODERS = new InjectionToken<typeof loadDecoders>('QR_DECODERS', {
  providedIn: 'root',
  factory: () => loadDecoders,
});

/** The part of the browser's BarcodeDetector that is used here. */
interface Detector {
  detect(source: HTMLVideoElement): Promise<{ rawValue: string }[]>;
}
interface DetectorClass {
  new (options: { formats: string[] }): Detector;
  getSupportedFormats(): Promise<string[]>;
}

/**
 * Gives a reader of QR codes for a camera's video. The browser's own
 * detector is used where it reads QR (Chrome on Android and macOS); anywhere
 * else the shipped decoders are fetched, only then. Nothing here is loaded
 * with the page: `load` is called when someone starts scanning.
 */
@Injectable({ providedIn: 'root' })
export class QrReader {
  private readonly document = inject(DOCUMENT);
  private readonly decoders = inject(QR_DECODERS);

  async load(): Promise<QrRead> {
    return (await this.builtIn()) ?? this.shipped();
  }

  private async builtIn(): Promise<QrRead | null> {
    const view = this.document.defaultView as (Window & { BarcodeDetector?: DetectorClass }) | null;
    const BarcodeDetector = view?.BarcodeDetector;
    if (!BarcodeDetector) return null;
    try {
      if (!(await BarcodeDetector.getSupportedFormats()).includes('qr_code')) return null;
      const detector = new BarcodeDetector({ formats: ['qr_code'] });
      return async (video) => (await detector.detect(video))[0]?.rawValue || null;
    } catch {
      return null;
    }
  }

  private async shipped(): Promise<QrRead> {
    const { first, second } = await this.decoders();
    const large = this.document.createElement('canvas');
    const small = this.document.createElement('canvas');
    return (video) => {
      const longest = Math.max(video.videoWidth, video.videoHeight);
      // The camera has not delivered a picture yet.
      if (!longest) return Promise.resolve(null);
      const scale = Math.min(1, FRAME_SIDE / longest);
      const frame = grab(large, video, scale);
      const text = (frame && first(frame)) ?? null;
      if (text) return Promise.resolve(text);
      const half = grab(small, video, scale / 2);
      return Promise.resolve((half && second(half)) ?? null);
    };
  }
}

/** The video's current picture, scaled, as pixels; null where a canvas cannot be read. */
function grab(canvas: HTMLCanvasElement, video: HTMLVideoElement, scale: number): Frame | null {
  const width = Math.max(1, Math.round(video.videoWidth * scale));
  const height = Math.max(1, Math.round(video.videoHeight * scale));
  if (canvas.width !== width) canvas.width = width;
  if (canvas.height !== height) canvas.height = height;
  const context = canvas.getContext('2d', { willReadFrequently: true });
  if (!context) return null;
  context.drawImage(video, 0, 0, width, height);
  return context.getImageData(0, 0, width, height);
}
