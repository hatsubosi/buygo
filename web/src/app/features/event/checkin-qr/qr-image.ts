/**
 * The picture 「存成圖片」 keeps: white, the QR, and one line with a title under
 * it. Nothing else goes on it, above all nothing personal: it may be passed
 * around. It is composed and saved in the browser; nothing is sent anywhere.
 */

/** The QR's smallest side in the picture, in pixels. */
export const QR_IMAGE_MIN_SIDE = 496;

const TITLE_HEIGHT = 56;
const TITLE_PADDING = 16;
const NAME_TITLE_MAX = 40;
/** Some browsers (iOS Safari) read the URL after the click has returned. */
export const REVOKE_AFTER_MS = 60_000;

/** `<prefix>-<title>.png`, with what a file name cannot hold replaced. */
export function qrImageName(title: string, prefix: string): string {
  // Trimmed first: a title of nothing but line breaks is no title.
  const safe = Array.from(title.trim().replace(/[/\\:*?"<>|\p{Cc}]/gu, '_'))
    .slice(0, NAME_TITLE_MAX)
    .join('')
    .trim();
  return safe ? `${prefix}-${safe}.png` : `${prefix}.png`;
}

/** The text, or as much of it as fits in `width` with … after it. */
export function fitText(text: string, width: number, measure: (s: string) => number): string {
  if (measure(text) <= width) return text;
  // By code point, so that a surrogate pair is never cut in half.
  const chars = Array.from(text);
  while (chars.length > 0 && measure(`${chars.join('')}…`) > width) chars.pop();
  return `${chars.join('')}…`;
}

/** A new canvas with the picture; `qr` is the square canvas the QR was drawn on. */
export function composeQrImage(qr: HTMLCanvasElement, title: string): HTMLCanvasElement {
  const side = Math.max(QR_IMAGE_MIN_SIDE, qr.width);
  const canvas = document.createElement('canvas');
  canvas.width = side;
  canvas.height = side + TITLE_HEIGHT;
  const context = canvas.getContext('2d');
  if (!context) throw new Error('no 2d context');
  context.fillStyle = '#fff';
  context.fillRect(0, 0, canvas.width, canvas.height);
  // The QR's modules stay sharp if it has to be scaled.
  context.imageSmoothingEnabled = false;
  context.drawImage(qr, 0, 0, side, side);
  context.fillStyle = '#000';
  context.font = 'bold 28px system-ui, sans-serif';
  context.textAlign = 'center';
  context.textBaseline = 'middle';
  const line = fitText(title, side - TITLE_PADDING * 2, (s) => context.measureText(s).width);
  context.fillText(line, side / 2, side + TITLE_HEIGHT / 2);
  return canvas;
}

/** Composes the picture and hands it to the browser as a PNG download; rejects if it cannot. */
export async function saveQrImage(
  qr: HTMLCanvasElement,
  title: string,
  prefix: string,
): Promise<void> {
  const canvas = composeQrImage(qr, title);
  const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/png'));
  if (!blob) throw new Error('no image');
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = qrImageName(title, prefix);
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), REVOKE_AFTER_MS);
}
