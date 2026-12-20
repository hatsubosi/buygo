/** Same limit as the backend (domain/image): at most 10 MiB of JPEG, PNG or WebP. */
export const MAX_IMAGE_BYTES = 10 << 20;
/** The long edge of what the server stores; the browser shrinks to it to send less. */
export const MAX_LONG_EDGE = 1600;
const ALLOWED_TYPES = new Set(['image/jpeg', 'image/png', 'image/webp']);
/**
 * High, because the server compresses the picture once more (to WebP): 0.85
 * added noise around small print, and what is stored is no smaller for it.
 */
const JPEG_QUALITY = 0.95;

/** A sentence to show beside the upload button. */
export class ImageError extends Error {}

/** The size to draw at: the long edge at most `max`, the aspect kept. */
export function scaledSize(
  width: number,
  height: number,
  max = MAX_LONG_EDGE,
): { width: number; height: number } {
  const long = Math.max(width, height);
  if (long <= max) return { width, height };
  const k = max / long;
  return { width: Math.max(1, Math.round(width * k)), height: Math.max(1, Math.round(height * k)) };
}

/** True unless the file can go up as it is: an allowed type, small enough, long edge ≤ 1600. */
export function needsReencode(type: string, bytes: number, width: number, height: number): boolean {
  return (
    !ALLOWED_TYPES.has(type) || bytes > MAX_IMAGE_BYTES || Math.max(width, height) > MAX_LONG_EDGE
  );
}

/**
 * Returns the file itself when it already fits, otherwise a JPEG redrawn with
 * the long edge at most 1600 (on white, so a transparent PNG does not turn
 * black). The server makes the final picture from either. Throws ImageError
 * when the browser cannot read it or the result is still over 10 MiB.
 */
export async function shrinkImage(file: Blob): Promise<Blob> {
  let bitmap: ImageBitmap;
  try {
    bitmap = await createImageBitmap(file);
  } catch {
    throw new ImageError('讀不了這個檔案，請換一張 JPEG、PNG 或 WebP 圖片');
  }
  try {
    if (!needsReencode(file.type, file.size, bitmap.width, bitmap.height)) return file;
    const size = scaledSize(bitmap.width, bitmap.height);
    const canvas = document.createElement('canvas');
    canvas.width = size.width;
    canvas.height = size.height;
    const ctx = canvas.getContext('2d');
    if (!ctx) throw new ImageError('這個瀏覽器不能縮小圖片，請換一張 10 MiB 以內的圖片');
    ctx.imageSmoothingQuality = 'high';
    // White under the picture's transparent parts: these are the file's own
    // pixels, not a colour of the page, so no theme token applies.
    ctx.fillStyle = '#ffffff';
    ctx.fillRect(0, 0, size.width, size.height);
    ctx.drawImage(bitmap, 0, 0, size.width, size.height);
    const blob = await new Promise<Blob | null>((resolve) =>
      canvas.toBlob(resolve, 'image/jpeg', JPEG_QUALITY),
    );
    if (!blob) throw new ImageError('這個瀏覽器不能縮小圖片，請換一張 10 MiB 以內的圖片');
    if (blob.size > MAX_IMAGE_BYTES) throw new ImageError('圖片縮小後仍超過 10 MiB，請換一張');
    return blob;
  } finally {
    bitmap.close();
  }
}
