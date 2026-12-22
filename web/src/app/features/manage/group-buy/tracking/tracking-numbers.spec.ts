import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { TrackingNumberSchema } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ManagerService } from '../../../../core/manager/manager.service';
import { TrackingNumbersComponent, type TrackingTarget } from './tracking-numbers';

const tn = (id: string, number: string, note = '') =>
  create(TrackingNumberSchema, { id, number, note });

@Component({
  imports: [TrackingNumbersComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<app-tracking-numbers
    heading="國內寄出的追蹤號碼"
    [numbers]="list()"
    [target]="target()"
    [cap]="cap()"
    (changed)="onChanged($event)"
  />`,
})
class HostComponent {
  readonly list = signal<ReturnType<typeof tn>[]>([]);
  readonly target = signal<TrackingTarget>({ case: 'orderId', value: 'o1' });
  readonly cap = signal(5);
  readonly emitted: ReturnType<typeof tn>[][] = [];
  onChanged(next: ReturnType<typeof tn>[]) {
    this.emitted.push(next);
    this.list.set(next);
  }
}

const text = (n: Element | null | undefined) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const overlay = () => document.querySelector('.cdk-overlay-container') as HTMLElement;

async function setup(list: ReturnType<typeof tn>[] = [], cap = 5) {
  const manager = {
    addTrackingNumber: vi.fn().mockResolvedValue({ trackingNumbers: [tn('t9', 'NEW')] }),
    updateTrackingNumber: vi.fn().mockResolvedValue({ trackingNumbers: [tn('t1', 'EDITED')] }),
    deleteTrackingNumber: vi.fn().mockResolvedValue({ trackingNumbers: [] }),
  };
  TestBed.configureTestingModule({ providers: [{ provide: ManagerService, useValue: manager }] });
  const fixture = TestBed.createComponent(HostComponent);
  fixture.componentInstance.list.set(list);
  fixture.componentInstance.cap.set(cap);
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
  };
  await settle();
  const el = fixture.nativeElement as HTMLElement;
  const button = (root: ParentNode, label: string): HTMLButtonElement => {
    const b = [...root.querySelectorAll<HTMLButtonElement>('button')].find(
      (x) => text(x) === label || x.getAttribute('aria-label') === label,
    );
    if (!b) throw new Error(`no button 「${label}」`);
    return b;
  };
  const add = (root: ParentNode): HTMLButtonElement => {
    const b = root.querySelector<HTMLButtonElement>('button[uiAdd]');
    if (!b) throw new Error('no add button');
    return b;
  };
  const type = (selector: string, value: string) => {
    const input = el.querySelector<HTMLInputElement>(selector);
    if (!input) throw new Error(`no ${selector}`);
    input.value = value;
    input.dispatchEvent(new Event('input'));
  };
  return { fixture, host: fixture.componentInstance, el, manager, settle, button, add, type };
}

afterEach(() => {
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

describe('TrackingNumbersComponent', () => {
  it('is only an add button while there are no numbers', async () => {
    const { el, add } = await setup();
    expect(el.querySelector('app-tracking-numbers')?.getAttribute('data-testid')).toBe(
      'tracking-numbers',
    );
    expect(el.querySelector('ui-sheet')).toBeNull();
    expect(el.querySelectorAll('button')).toHaveLength(1);
    expect(text(add(el)).replaceAll(' ', '')).toBe('+加上追蹤號碼國內寄出');
  });

  it('lists each number with its note and named buttons', async () => {
    const { el } = await setup([tn('t1', 'TW0012345', '黑貓，第 1 箱'), tn('t2', '998877')]);
    expect(text(el.querySelector('h3'))).toBe('國內寄出的追蹤號碼');
    const rows = [...el.querySelectorAll('[data-tracking]')];
    expect(rows.map((r) => r.getAttribute('data-tracking'))).toEqual(['t1', 't2']);
    expect(text(rows[0].querySelector('.number'))).toBe('TW0012345');
    expect(text(rows[0].querySelector('.note'))).toBe('黑貓，第 1 箱');
    expect(rows[1].querySelector('.note')).toBeNull();
    expect(
      [...rows[0].querySelectorAll('button')].map((b) => b.getAttribute('aria-label')),
    ).toEqual(['修改追蹤號碼 TW0012345', '刪除追蹤號碼 TW0012345']);
  });

  it('adds a number with its note, sends it on its own and emits the new list', async () => {
    const { el, host, manager, settle, button, type, add } = await setup();
    add(el).click();
    await settle();
    // Focus goes to the first field; the second says it is optional and what it is for.
    expect(document.activeElement).toBe(el.querySelector('[data-testid="tracking-number"]'));
    expect(text(el.querySelector('form'))).toContain('備註（選填）');
    expect(text(el.querySelector('form'))).toContain('例如物流商，或第幾箱');
    expect(el.querySelector('[data-testid="tracking-number"]')?.getAttribute('maxlength')).toBe(
      '40',
    );
    expect(el.querySelector('[data-testid="tracking-note"]')?.getAttribute('maxlength')).toBe('30');
    type('[data-testid="tracking-number"]', '  TW555  ');
    type('[data-testid="tracking-note"]', ' 黑貓 ');
    button(el, '儲存').click();
    await settle();
    expect(manager.addTrackingNumber).toHaveBeenCalledWith({
      target: { case: 'orderId', value: 'o1' },
      number: 'TW555',
      note: '黑貓',
    });
    expect(host.emitted).toHaveLength(1);
    expect(host.emitted[0].map((t) => t.number)).toEqual(['NEW']);
    expect(el.querySelector('form')).toBeNull();
    expect(text(el.querySelector('[data-tracking="t9"]'))).toContain('NEW');
  });

  it('refuses an empty number without a request', async () => {
    const { el, manager, settle, button, type, add } = await setup();
    add(el).click();
    await settle();
    type('[data-testid="tracking-number"]', '   ');
    button(el, '儲存').click();
    await settle();
    expect(manager.addTrackingNumber).not.toHaveBeenCalled();
    expect(text(el.querySelector('form'))).toContain('請填追蹤號碼');
  });

  it('edits a number in the form, then puts focus back on its 修改', async () => {
    const { el, host, manager, settle, button, type } = await setup([tn('t1', 'OLD', '舊')]);
    button(el, '修改追蹤號碼 OLD').click();
    await settle();
    const number = el.querySelector<HTMLInputElement>('[data-testid="tracking-number"]');
    expect(number?.value).toBe('OLD');
    expect(el.querySelector<HTMLInputElement>('[data-testid="tracking-note"]')?.value).toBe('舊');
    expect(el.querySelector('[data-tracking="t1"]')?.classList).toContain('is-lit');
    type('[data-testid="tracking-number"]', 'EDITED');
    button(el, '儲存').click();
    await settle();
    expect(manager.updateTrackingNumber).toHaveBeenCalledWith('t1', 'EDITED', '舊');
    expect(host.list().map((t) => t.number)).toEqual(['EDITED']);
    expect(document.activeElement).toBe(button(el, '修改追蹤號碼 EDITED'));
  });

  it('cancelling closes the form without a request and returns focus', async () => {
    const { el, manager, settle, button } = await setup([tn('t1', 'AAA')]);
    const edit = button(el, '修改追蹤號碼 AAA');
    edit.click();
    await settle();
    button(el, '取消').click();
    await settle();
    expect(el.querySelector('form')).toBeNull();
    expect(manager.updateTrackingNumber).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(edit);
  });

  it('deletes only after the confirmation, then emits the list', async () => {
    const { el, host, manager, settle, button, add } = await setup([tn('t1', 'AAA')]);
    button(el, '刪除追蹤號碼 AAA').click();
    await settle();
    expect(manager.deleteTrackingNumber).not.toHaveBeenCalled();
    expect(text(overlay())).toContain('刪除這個追蹤號碼？');
    button(overlay(), '取消').click();
    await settle();
    expect(manager.deleteTrackingNumber).not.toHaveBeenCalled();

    button(el, '刪除追蹤號碼 AAA').click();
    await settle();
    button(overlay(), '刪除').click();
    await settle();
    expect(manager.deleteTrackingNumber).toHaveBeenCalledWith('t1');
    expect(host.emitted).toEqual([[]]);
    expect(el.querySelector('ui-sheet')).toBeNull();
    expect(document.activeElement).toBe(add(el));
  });

  it('shows the server message inside the confirmation when the delete fails', async () => {
    const { el, host, manager, settle, button } = await setup([tn('t1', 'AAA')]);
    manager.deleteTrackingNumber.mockRejectedValue(
      new ConnectError('找不到這個追蹤號碼', Code.NotFound),
    );
    button(el, '刪除追蹤號碼 AAA').click();
    await settle();
    button(overlay(), '刪除').click();
    await settle();
    expect(text(overlay())).toContain('找不到這個追蹤號碼');
    expect(host.emitted).toEqual([]);
  });

  it('shows the server message in the form and keeps what was typed', async () => {
    const { el, host, manager, settle, button, type, add } = await setup();
    manager.addTrackingNumber.mockRejectedValue(
      new ConnectError('這張訂單最多 5 個追蹤號碼', Code.FailedPrecondition),
    );
    add(el).click();
    await settle();
    type('[data-testid="tracking-number"]', 'KEEP');
    type('[data-testid="tracking-note"]', '備註');
    button(el, '儲存').click();
    await settle();
    expect(text(el.querySelector('[data-testid="tracking-error"]'))).toBe(
      '這張訂單最多 5 個追蹤號碼',
    );
    expect(el.querySelector<HTMLInputElement>('[data-testid="tracking-number"]')?.value).toBe(
      'KEEP',
    );
    expect(el.querySelector<HTMLInputElement>('[data-testid="tracking-note"]')?.value).toBe('備註');
    expect(host.emitted).toEqual([]);
    // Ready to try again.
    expect(button(el, '儲存').disabled).toBe(false);
  });

  it('turns every button off while a request is in flight', async () => {
    const { el, manager, settle, button, type } = await setup([tn('t1', 'AAA')]);
    let release!: (v: unknown) => void;
    manager.addTrackingNumber.mockReturnValue(new Promise((r) => (release = r)));
    button(el, '新增追蹤號碼').click();
    await settle();
    type('[data-testid="tracking-number"]', 'NEW');
    button(el, '儲存').click();
    await settle();
    expect(button(el, '儲存').disabled).toBe(true);
    expect(button(el, '取消').disabled).toBe(true);
    expect(button(el, '修改追蹤號碼 AAA').disabled).toBe(true);
    expect(button(el, '刪除追蹤號碼 AAA').disabled).toBe(true);
    // A second submit while waiting sends nothing more.
    el.querySelector('form')?.dispatchEvent(new Event('submit'));
    await settle();
    expect(manager.addTrackingNumber).toHaveBeenCalledTimes(1);
    release({ trackingNumbers: [tn('t1', 'AAA'), tn('t2', 'NEW')] });
    await settle();
    expect(button(el, '修改追蹤號碼 AAA').disabled).toBe(false);
  });

  it('replaces the add button with 「最多 N 個」 at the cap', async () => {
    const { el } = await setup([tn('t1', 'A'), tn('t2', 'B')], 2);
    expect(text(el.querySelector('[data-testid="tracking-cap"]'))).toBe('最多 2 個');
    expect(text(el)).not.toContain('新增追蹤號碼');
  });

  it('offers adding while under the cap', async () => {
    const { el, button } = await setup([tn('t1', 'A')], 2);
    expect(el.querySelector('[data-testid="tracking-cap"]')).toBeNull();
    expect(button(el, '新增追蹤號碼')).toBeTruthy();
  });

  it('drops a half-typed form and a late answer when the target changes', async () => {
    const { el, host, manager, settle, button, type } = await setup([tn('t1', 'AAA')]);
    let release!: (v: unknown) => void;
    manager.addTrackingNumber.mockReturnValue(new Promise((r) => (release = r)));
    button(el, '新增追蹤號碼').click();
    await settle();
    type('[data-testid="tracking-number"]', 'HALF');
    button(el, '儲存').click();
    await settle();
    host.target.set({ case: 'orderId', value: 'o2' });
    host.list.set([tn('x1', 'OTHER')]);
    await settle();
    expect(el.querySelector('form')).toBeNull();
    expect(text(el.querySelector('[data-tracking="x1"]'))).toBe('OTHER 修改 刪除');
    release({ trackingNumbers: [tn('t9', 'LATE')] });
    await settle();
    expect(host.emitted).toEqual([]);
    expect(el.querySelector('[data-tracking="t9"]')).toBeNull();
    // The new form starts empty.
    button(el, '新增追蹤號碼').click();
    await settle();
    expect(el.querySelector<HTMLInputElement>('[data-testid="tracking-number"]')?.value).toBe('');
    expect(button(el, '儲存').disabled).toBe(false);
  });

  it('names the group buy target for numbers sent from overseas', async () => {
    const { el, host, manager, settle, button, type, add } = await setup();
    host.target.set({ case: 'groupBuyId', value: 'g1' });
    await settle();
    expect(text(el)).toContain('海外寄出');
    add(el).click();
    await settle();
    type('[data-testid="tracking-number"]', 'JP1');
    button(el, '儲存').click();
    await settle();
    expect(manager.addTrackingNumber).toHaveBeenCalledWith({
      target: { case: 'groupBuyId', value: 'g1' },
      number: 'JP1',
      note: '',
    });
  });

  it('renders user text as plain text', async () => {
    const { el } = await setup([tn('t1', '<b>x</b>', '<i>y</i>')]);
    expect(el.querySelector('.number b')).toBeNull();
    expect(text(el.querySelector('.number'))).toBe('<b>x</b>');
  });
});
