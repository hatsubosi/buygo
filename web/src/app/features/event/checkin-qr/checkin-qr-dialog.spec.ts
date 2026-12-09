import { DIALOG_DATA } from '@angular/cdk/dialog';
import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { describe, expect, it, vi } from 'vitest';
import { UserRefSchema } from '../../../core/api/gen/buygo/v1/common_pb';
import {
  RegistrationItemSchema,
  RegistrationSchema,
} from '../../../core/api/gen/buygo/v1/event_pb';
import { UiDialogRef } from '../../../shared/ui/dialog/dialog.service';
import {
  CheckinQrDialogComponent,
  checkinQrData,
  QrDrawer,
  type CheckinQrData,
} from './checkin-qr-dialog';

const DATA: CheckinQrData = {
  url: 'https://buygo.example/checkin/code-123',
  eventTitle: '12/20 桌遊聚會',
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
  const fixture = TestBed.createComponent(CheckinQrDialogComponent);
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  return { el: fixture.nativeElement as HTMLElement, draw };
}

describe('CheckinQrDialogComponent', () => {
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
    expect(text).toContain('現場請出示給主辦人掃描。可以先截圖，自己沒有網路時出示截圖也可以。');
    expect(text).not.toContain('code-123');
    expect(el.querySelector('[role="alert"]')).toBeNull();
  });

  it('says so when the QR cannot be drawn', async () => {
    const { el } = await setup(vi.fn().mockRejectedValue(new Error('no canvas')));
    expect(el.querySelector('[role="alert"]')?.textContent).toContain('QR 畫不出來');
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
      url: 'https://buygo.example/checkin/abc',
      eventTitle: '12/20 桌遊聚會',
      name: '小明',
      items: '入場 ×2、午餐便當 ×1',
    });
  });
});
