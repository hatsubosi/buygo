import { afterEach, describe, expect, it, vi } from 'vitest';
import { composeQrImage, fitText, qrImageName } from './qr-image';

describe('qrImageName', () => {
  it('names the file after the title', () => {
    expect(qrImageName('12-20 桌遊聚會', '報到QR')).toBe('報到QR-12-20 桌遊聚會.png');
  });

  it.each(['/', '\\', ':', '*', '?', '"', '<', '>', '|', '\u0000', '\n', '\u007f', '\u0085'])(
    'replaces %j',
    (c) => {
      expect(qrImageName(`甲${c}乙`, '報到QR')).toBe('報到QR-甲_乙.png');
    },
  );

  it('keeps 40 characters of a long title, never half of one', () => {
    expect(qrImageName('字'.repeat(60), '報到QR')).toBe(`報到QR-${'字'.repeat(40)}.png`);
    expect(qrImageName('🎲'.repeat(60), '報到QR')).toBe(`報到QR-${'🎲'.repeat(40)}.png`);
  });

  it('starts with the prefix it is given', () => {
    expect(qrImageName('大阪藥妝', '取貨QR')).toBe('取貨QR-大阪藥妝.png');
    expect(qrImageName('', '取貨QR')).toBe('取貨QR.png');
  });

  it('has no title part when there is no title', () => {
    expect(qrImageName('', '報到QR')).toBe('報到QR.png');
    expect(qrImageName('   ', '報到QR')).toBe('報到QR.png');
    expect(qrImageName('\n', '報到QR')).toBe('報到QR.png');
    expect(qrImageName('\t', '報到QR')).toBe('報到QR.png');
    expect(qrImageName(' \r\n ', '報到QR')).toBe('報到QR.png');
  });
});

describe('fitText', () => {
  const measure = (s: string) => Array.from(s).length * 10;

  it('leaves a line that fits alone', () => {
    expect(fitText('桌遊聚會', 40, measure)).toBe('桌遊聚會');
  });

  it('cuts a longer one and ends it with …', () => {
    expect(fitText('週末桌遊聚會', 40, measure)).toBe('週末桌…');
    expect(fitText('🎲🎲🎲', 20, measure)).toBe('🎲…');
  });
});

describe('composeQrImage', () => {
  afterEach(() => vi.restoreAllMocks());

  it('cuts a title wider than the picture', () => {
    const fillText = vi.fn();
    const context = {
      fillRect: vi.fn(),
      drawImage: vi.fn(),
      fillText,
      measureText: (s: string) => ({ width: Array.from(s).length * 10 }),
    };
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(
      context as unknown as CanvasRenderingContext2D,
    );
    composeQrImage(document.createElement('canvas'), '字'.repeat(60));
    // 496 wide, 16 of padding each side: 46 characters of 10 fit, one of them the ….
    expect(fillText.mock.calls.map((c) => c[0])).toEqual([`${'字'.repeat(45)}…`]);
  });
});
