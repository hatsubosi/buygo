import { DIALOG_DATA } from '@angular/cdk/dialog';
import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { UserRefSchema } from '../../../core/api/gen/buygo/v1/common_pb';
import {
  RegistrationItemSchema,
  RegistrationSchema,
} from '../../../core/api/gen/buygo/v1/event_pb';
import { UiDialogRef } from '../../../shared/ui/dialog/dialog.service';
import { checkinQrData, QrDialogComponent, QrDrawer, type QrDialogData } from './checkin-qr-dialog';
import { REVOKE_AFTER_MS } from './qr-image';

const DATA: QrDialogData = {
  kind: 'checkin',
  dialogTitle: '報到 QR',
  canvasLabel: '報到 QR，現場給主辦人掃描',
  hint: '現場請出示給主辦人掃描。可以先存成圖片，自己沒有網路時出示圖片也可以。',
  filePrefix: '報到QR',
  url: 'https://buygo.example/checkin/code-123',
  subject: '12/20 桌遊聚會',
  name: '小明',
  items: '入場 ×1、午餐便當 ×1',
};

async function setup(draw = vi.fn().mockResolvedValue(undefined)) {
  TestBed.configureTestingModule({
    providers: [
      { provide: DIALOG_DATA, useValue: DATA },
      { provide: UiDialogRef, useValue: new UiDialogRef(false) },
      { provide: QrDrawer, useValue: { draw } },
    ],
  });
  const fixture = TestBed.createComponent(QrDialogComponent);
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  return { el: fixture.nativeElement as HTMLElement, draw, fixture };
}

/** jsdom has no canvas: a context that records the text drawn, and a download that records itself. */
function fakeBrowser(blob: Blob | null = new Blob(['png'], { type: 'image/png' })) {
  const context = {
    fillRect: vi.fn(),
    drawImage: vi.fn(),
    fillText: vi.fn(),
    strokeText: vi.fn(),
    measureText: (s: string) => ({ width: s.length * 10 }),
  };
  const getContext = vi
    .spyOn(HTMLCanvasElement.prototype, 'getContext')
    .mockReturnValue(context as unknown as CanvasRenderingContext2D);
  const toBlob = vi
    .spyOn(HTMLCanvasElement.prototype, 'toBlob')
    .mockImplementation((done) => done(blob));
  const downloads: { name: string; href: string }[] = [];
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
    this: HTMLAnchorElement,
  ) {
    downloads.push({ name: this.download, href: this.href });
  });
  const create = vi.fn().mockReturnValue('blob:qr');
  const revoke = vi.fn();
  URL.createObjectURL = create;
  URL.revokeObjectURL = revoke;
  return { context, getContext, toBlob, downloads, create, revoke, blob };
}

function saveButton(el: HTMLElement): HTMLButtonElement | undefined {
  return Array.from(el.querySelectorAll('button')).find(
    (b) => b.textContent?.trim() === '存成圖片',
  );
}

describe('QrDialogComponent', () => {
  it('draws the link as a QR and carries it on the wrapper for tests', async () => {
    const { el, draw } = await setup();
    const qr = el.querySelector('[data-testid="checkin-qr"]');
    expect(qr?.getAttribute('data-checkin-url')).toBe(DATA.url);
    const canvas = el.querySelector('canvas');
    expect(draw).toHaveBeenCalledWith(canvas, DATA.url);
    expect(canvas?.getAttribute('role')).toBe('img');
    expect(canvas?.getAttribute('aria-label')).toBeTruthy();
  });

  it('shows the event, the name and how to use it, but never the code itself', async () => {
    const { el } = await setup();
    const text = el.textContent ?? '';
    expect(text).toContain('12/20 桌遊聚會');
    expect(text).toContain('小明');
    expect(text).toContain('入場 ×1、午餐便當 ×1');
    expect(text).toContain(
      '現場請出示給主辦人掃描。可以先存成圖片，自己沒有網路時出示圖片也可以。',
    );
    expect(text).not.toContain('code-123');
    expect(el.querySelector('[role="alert"]')).toBeNull();
  });

  it('says so when the QR cannot be drawn', async () => {
    const { el } = await setup(vi.fn().mockRejectedValue(new Error('no canvas')));
    expect(el.querySelector('[role="alert"]')?.textContent).toContain('QR 畫不出來');
    expect(saveButton(el)).toBeUndefined();
  });

  it('cannot save before the QR is drawn', async () => {
    TestBed.configureTestingModule({
      providers: [
        { provide: DIALOG_DATA, useValue: DATA },
        { provide: UiDialogRef, useValue: new UiDialogRef(false) },
        { provide: QrDrawer, useValue: { draw: () => new Promise<void>(() => undefined) } },
      ],
    });
    const fixture = TestBed.createComponent(QrDialogComponent);
    fixture.detectChanges();
    expect(saveButton(fixture.nativeElement as HTMLElement)?.disabled).toBe(true);
  });
});

describe('QrDialogComponent 存成圖片', () => {
  const { createObjectURL, revokeObjectURL } = URL;

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    URL.createObjectURL = createObjectURL;
    URL.revokeObjectURL = revokeObjectURL;
  });

  it('puts only the QR and the title on the picture, not the name or the items', async () => {
    const { el } = await setup();
    const browser = fakeBrowser();
    saveButton(el)?.click();
    await vi.waitFor(() => expect(browser.downloads).toHaveLength(1));
    expect(browser.context.fillText.mock.calls.map((c) => c[0])).toEqual(['12/20 桌遊聚會']);
    expect(browser.context.strokeText).not.toHaveBeenCalled();
    expect(browser.context.drawImage).toHaveBeenCalledExactlyOnceWith(
      el.querySelector('canvas'),
      0,
      0,
      496,
      496,
    );
    expect(browser.context.fillRect).toHaveBeenCalledWith(0, 0, 496, 552);
  });

  it('downloads a PNG named after the title, then lets the URL go', async () => {
    const { el } = await setup();
    const browser = fakeBrowser();
    vi.useFakeTimers();
    saveButton(el)?.click();
    await vi.advanceTimersByTimeAsync(0);
    expect(browser.toBlob).toHaveBeenCalledWith(expect.any(Function), 'image/png');
    expect(browser.create).toHaveBeenCalledWith(browser.blob);
    expect(browser.downloads).toEqual([{ name: '報到QR-12_20 桌遊聚會.png', href: 'blob:qr' }]);
    expect(browser.revoke).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(REVOKE_AFTER_MS);
    expect(browser.revoke).toHaveBeenCalledExactlyOnceWith('blob:qr');
  });

  it.each([
    ['there is no image', () => fakeBrowser(null)],
    [
      'the canvas throws',
      () => {
        const browser = fakeBrowser();
        browser.toBlob.mockImplementation(() => {
          throw new Error('tainted');
        });
        return browser;
      },
    ],
  ])('says so when %s', async (_, broken) => {
    const { el, fixture } = await setup();
    const browser = broken();
    saveButton(el)?.click();
    await vi.waitFor(() => {
      fixture.detectChanges();
      expect(el.querySelector('[role="alert"]')?.textContent).toContain('圖片存不了');
    });
    expect(browser.downloads).toEqual([]);
  });
});

describe('QrDialogComponent for a pickup QR', () => {
  const { createObjectURL, revokeObjectURL } = URL;

  afterEach(() => {
    vi.restoreAllMocks();
    URL.createObjectURL = createObjectURL;
    URL.revokeObjectURL = revokeObjectURL;
  });

  it('takes its title, label, hint and file name from the data', async () => {
    TestBed.configureTestingModule({
      providers: [
        {
          provide: DIALOG_DATA,
          useValue: {
            ...DATA,
            kind: 'pickup',
            dialogTitle: '取貨 QR',
            canvasLabel: '取貨的圖',
            hint: '取貨的說明',
            filePrefix: '取貨QR',
            url: 'https://buygo.example/pickup/code-123',
            subject: '大阪藥妝',
          },
        },
        { provide: UiDialogRef, useValue: new UiDialogRef(false) },
        { provide: QrDrawer, useValue: { draw: vi.fn().mockResolvedValue(undefined) } },
      ],
    });
    const fixture = TestBed.createComponent(QrDialogComponent);
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    expect(el.textContent).toContain('取貨 QR');
    expect(el.textContent).toContain('取貨的說明');
    expect(el.textContent).not.toContain('現場請出示');
    expect(el.querySelector('canvas')?.getAttribute('aria-label')).toBe('取貨的圖');
    const qr = el.querySelector('[data-testid="pickup-qr"]');
    expect(qr?.getAttribute('data-pickup-url')).toBe('https://buygo.example/pickup/code-123');
    expect(el.querySelector('[data-testid="checkin-qr"]')).toBeNull();
    const browser = fakeBrowser();
    saveButton(el)?.click();
    await vi.waitFor(() => expect(browser.downloads).toHaveLength(1));
    expect(browser.downloads[0].name).toBe('取貨QR-大阪藥妝.png');
    expect(browser.context.fillText.mock.calls.map((c) => c[0])).toEqual(['大阪藥妝']);
  });
});

describe('checkinQrData', () => {
  it('builds the link from the code and lists the seats', () => {
    const r = create(RegistrationSchema, {
      checkinCode: 'abc',
      eventTitle: '舊標題',
      user: create(UserRefSchema, { displayName: '小明' }),
      items: [
        create(RegistrationItemSchema, { itemName: '入場', quantity: 2 }),
        create(RegistrationItemSchema, { itemName: '午餐便當', quantity: 1 }),
      ],
    });
    expect(checkinQrData('https://buygo.example', r, '12/20 桌遊聚會')).toEqual({
      kind: 'checkin',
      dialogTitle: '報到 QR',
      canvasLabel: '報到 QR，現場給主辦人掃描',
      hint: '現場請出示給主辦人掃描。可以先存成圖片，自己沒有網路時出示圖片也可以。',
      filePrefix: '報到QR',
      url: 'https://buygo.example/checkin/abc',
      subject: '12/20 桌遊聚會',
      name: '小明',
      items: '入場 ×2、午餐便當 ×1',
    });
  });
});
