import { toCanvas } from 'qrcode';

/**
 * Draws a QR on a canvas with the qrcode package: black on white, error
 * correction M, a 4-module quiet zone, `width` pixels a side.
 *
 * qrcode is imported here, at the top of a module of our own, and this module
 * is what gets fetched on use. Fetching the package itself that way
 * (`await import('qrcode')`) builds a chunk that hands nothing over: it is a
 * CommonJS package, and the production build drops what it exports.
 */
export function drawQr(canvas: HTMLCanvasElement, text: string, width: number): Promise<void> {
  return toCanvas(canvas, text, {
    errorCorrectionLevel: 'M',
    margin: 4,
    width,
    color: { dark: '#000000ff', light: '#ffffffff' },
  });
}
