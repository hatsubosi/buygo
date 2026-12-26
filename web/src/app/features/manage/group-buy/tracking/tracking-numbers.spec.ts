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
    [bare]="bare()"
    (changed)="onChanged($event)"
  />`,
})
class HostComponent {
  readonly list = signal<ReturnType<typeof tn>[]>([]);
  readonly target = signal<TrackingTarget>({ case: 'orderId', value: 'o1' });
  readonly cap = signal(5);
  readonly bare = signal(false);
  readonly emitted: ReturnType<typeof tn>[][] = [];
  onChanged(next: ReturnType<typeof tn>[]) {
    this.emitted.push(next);
    this.list.set(next);
  }
}

const text = (n: Element | null | undefined) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const form = (root: ParentNode) => root.querySelector('form') as HTMLFormElement;
const overlay = () => document.querySelector('.cdk-overlay-container') as HTMLElement;

async function setup(list: ReturnType<typeof tn>[] = [], cap = 5, bare = false) {
  const manager = {
    addTrackingNumber: vi.fn().mockResolvedValue({ trackingNumbers: [tn('t9', 'NEW')] }),
    updateTrackingNumber: vi.fn().mockResolvedValue({ trackingNumbers: [tn('t1', 'EDITED')] }),
    deleteTrackingNumber: vi.fn().mockResolvedValue({ trackingNumbers: [] }),
  };
  TestBed.configureTestingModule({ providers: [{ provide: ManagerService, useValue: manager }] });
  const fixture = TestBed.createComponent(HostComponent);
  fixture.componentInstance.list.set(list);
  fixture.componentInstance.cap.set(cap);
  fixture.componentInstance.bare.set(bare);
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
    const b = root.querySelector<HTMLButtonElement>('button[data-act="add"]');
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
  it('with no numbers it is the same sheet: the heading, the add button and one quiet line', async () => {
    const { el, add } = await setup();
    expect(el.querySelector('app-tracking-numbers')?.getAttribute('data-testid')).toBe(
      'tracking-numbers',
    );
    expect(text(el.querySelector('ui-sheet header h3'))).toBe('國內寄出的追蹤號碼');
    expect(el.querySelectorAll('button')).toHaveLength(1);
    expect(add(el).closest('header')).not.toBeNull();
    expect(text(add(el))).toBe('新增');
    expect(add(el).getAttribute('aria-label')).toBe('新增追蹤號碼');
    expect(text(el.querySelector('[data-testid="tracking-empty"]'))).toBe('還沒有追蹤號碼。');
    expect(el.querySelector('[data-tracking]')).toBeNull();
  });

  it('drops the quiet line once there is a number', async () => {
    const { el } = await setup([tn('t1', 'AAA')]);
    expect(el.querySelector('[data-testid="tracking-empty"]')).toBeNull();
  });

  it('lists each number with its note and one named 編輯 button', async () => {
    const { el } = await setup([tn('t1', 'TW0012345', '黑貓，第 1 箱'), tn('t2', '998877')]);
    expect(text(el.querySelector('h3'))).toBe('國內寄出的追蹤號碼');
    const rows = [...el.querySelectorAll('[data-tracking]')];
    expect(rows.map((r) => r.getAttribute('data-tracking'))).toEqual(['t1', 't2']);
    expect(text(rows[0].querySelector('.number'))).toBe('TW0012345');
    expect(text(rows[0].querySelector('.note'))).toBe('黑貓，第 1 箱');
    expect(rows[1].querySelector('.note')).toBeNull();
    for (const [i, number] of ['TW0012345', '998877'].entries()) {
      const buttons = [...rows[i].querySelectorAll('button')];
      expect(buttons.map((b) => b.getAttribute('aria-label'))).toEqual([`編輯追蹤號碼 ${number}`]);
      expect(text(buttons[0])).toBe('編輯');
      expect(rows[i].querySelector('[data-act="delete"]')).toBeNull();
    }
    expect(el.querySelector('.foot')).toBeNull();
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
    expect(text(form(el).querySelector('[type="submit"]'))).toBe('新增');
    button(form(el), '新增').click();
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
    // After adding, focus is on the header's add button.
    expect(document.activeElement).toBe(add(el));
  });

  it('refuses an empty number without a request', async () => {
    const { el, manager, settle, button, type, add } = await setup();
    add(el).click();
    await settle();
    type('[data-testid="tracking-number"]', '   ');
    button(form(el), '新增').click();
    await settle();
    expect(manager.addTrackingNumber).not.toHaveBeenCalled();
    expect(text(el.querySelector('form'))).toContain('請填寫追蹤號碼');
  });

  it('edits a number in the form, then puts focus back on its 編輯', async () => {
    const { el, host, manager, settle, button, type } = await setup([tn('t1', 'OLD', '舊')]);
    button(el, '編輯追蹤號碼 OLD').click();
    await settle();
    const number = el.querySelector<HTMLInputElement>('[data-testid="tracking-number"]');
    expect(number?.value).toBe('OLD');
    expect(el.querySelector<HTMLInputElement>('[data-testid="tracking-note"]')?.value).toBe('舊');
    expect(el.querySelector('[data-tracking="t1"]')?.classList).toContain('is-lit');
    type('[data-testid="tracking-number"]', 'EDITED');
    expect(text(form(el).querySelector('[type="submit"]'))).toBe('儲存修改');
    button(form(el), '儲存修改').click();
    await settle();
    expect(manager.updateTrackingNumber).toHaveBeenCalledWith('t1', 'EDITED', '舊');
    expect(host.list().map((t) => t.number)).toEqual(['EDITED']);
    expect(document.activeElement).toBe(button(el, '編輯追蹤號碼 EDITED'));
  });

  it('cancelling closes the form without a request and returns focus', async () => {
    const { el, manager, settle, button } = await setup([tn('t1', 'AAA')]);
    const edit = button(el, '編輯追蹤號碼 AAA');
    edit.click();
    await settle();
    button(el, '取消').click();
    await settle();
    expect(el.querySelector('form')).toBeNull();
    expect(manager.updateTrackingNumber).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(edit);
  });

  it('cancelling an add returns focus to the header add button', async () => {
    const { el, settle, button, add } = await setup([tn('t1', 'AAA')]);
    add(el).click();
    await settle();
    expect(form(el).querySelector('[data-act="delete"]')).toBeNull();
    button(el, '取消').click();
    await settle();
    expect(el.querySelector('form')).toBeNull();
    expect(document.activeElement).toBe(add(el));
  });

  it('puts the add button in the sheet header and turns it off while the form is open', async () => {
    const { el, settle, button, add } = await setup([tn('t1', 'AAA')]);
    expect(add(el).closest('header')).not.toBeNull();
    expect(add(el).getAttribute('aria-label')).toBe('新增追蹤號碼');
    expect(add(el).disabled).toBe(false);
    add(el).click();
    await settle();
    expect(add(el).closest('header')).not.toBeNull();
    expect(add(el).disabled).toBe(true);
    button(el, '取消').click();
    await settle();
    expect(add(el).disabled).toBe(false);
  });

  it('offers delete only while editing, and only after the confirmation', async () => {
    const { el, host, manager, settle, button, add } = await setup([tn('t1', 'AAA')]);
    expect(el.querySelector('[data-act="delete"]')).toBeNull();
    button(el, '編輯追蹤號碼 AAA').click();
    await settle();
    const del = el.querySelector<HTMLButtonElement>('form [data-act="delete"]');
    expect(text(del)).toBe('刪除這個追蹤號碼');
    del?.click();
    await settle();
    expect(manager.deleteTrackingNumber).not.toHaveBeenCalled();
    expect(text(overlay())).toContain('刪除這個追蹤號碼？');
    button(overlay(), '取消').click();
    await settle();
    expect(manager.deleteTrackingNumber).not.toHaveBeenCalled();

    el.querySelector<HTMLButtonElement>('form [data-act="delete"]')?.click();
    await settle();
    button(overlay(), '刪除').click();
    await settle();
    expect(manager.deleteTrackingNumber).toHaveBeenCalledWith('t1');
    expect(host.emitted).toEqual([[]]);
    expect(el.querySelector('[data-tracking]')).toBeNull();
    expect(el.querySelector('form')).toBeNull();
    expect(text(el.querySelector('[data-testid="tracking-empty"]'))).toBe('還沒有追蹤號碼。');
    expect(add(el).closest('header')).not.toBeNull();
    expect(document.activeElement).toBe(add(el));
  });

  it('after deleting one of several, focus is on the header add button', async () => {
    const { el, host, manager, settle, button, add } = await setup([
      tn('t1', 'AAA'),
      tn('t2', 'BBB'),
    ]);
    manager.deleteTrackingNumber.mockResolvedValue({ trackingNumbers: [tn('t2', 'BBB')] });
    button(el, '編輯追蹤號碼 AAA').click();
    await settle();
    el.querySelector<HTMLButtonElement>('form [data-act="delete"]')?.click();
    await settle();
    button(overlay(), '刪除').click();
    await settle();
    expect(host.emitted).toEqual([[tn('t2', 'BBB')]]);
    expect(el.querySelector('[data-tracking="t1"]')).toBeNull();
    expect(el.querySelector('form')).toBeNull();
    expect(add(el).closest('header')).not.toBeNull();
    expect(document.activeElement).toBe(add(el));
  });

  it('shows the server message inside the confirmation when the delete fails', async () => {
    const { el, host, manager, settle, button } = await setup([tn('t1', 'AAA')]);
    manager.deleteTrackingNumber.mockRejectedValue(
      new ConnectError('找不到這個追蹤號碼', Code.NotFound),
    );
    button(el, '編輯追蹤號碼 AAA').click();
    await settle();
    el.querySelector<HTMLButtonElement>('form [data-act="delete"]')?.click();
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
    button(form(el), '新增').click();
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
    expect(button(form(el), '新增').disabled).toBe(false);
  });

  it('turns every button off while a request is in flight', async () => {
    const { el, manager, settle, button, add, type } = await setup([tn('t1', 'AAA')]);
    let release!: (v: unknown) => void;
    manager.addTrackingNumber.mockReturnValue(new Promise((r) => (release = r)));
    add(el).click();
    await settle();
    type('[data-testid="tracking-number"]', 'NEW');
    button(form(el), '新增').click();
    await settle();
    expect(button(form(el), '新增').disabled).toBe(true);
    expect(button(el, '取消').disabled).toBe(true);
    expect(button(el, '編輯追蹤號碼 AAA').disabled).toBe(true);
    expect(add(el).disabled).toBe(true);
    // A second submit while waiting sends nothing more.
    el.querySelector('form')?.dispatchEvent(new Event('submit'));
    await settle();
    expect(manager.addTrackingNumber).toHaveBeenCalledTimes(1);
    release({ trackingNumbers: [tn('t1', 'AAA'), tn('t2', 'NEW')] });
    await settle();
    expect(button(el, '編輯追蹤號碼 AAA').disabled).toBe(false);
    expect(add(el).disabled).toBe(false);
  });

  it('turns the delete button off while a request is in flight', async () => {
    const { el, manager, settle, button, type } = await setup([tn('t1', 'AAA')]);
    manager.updateTrackingNumber.mockReturnValue(new Promise(() => undefined));
    button(el, '編輯追蹤號碼 AAA').click();
    await settle();
    type('[data-testid="tracking-number"]', 'B');
    button(form(el), '儲存修改').click();
    await settle();
    expect(el.querySelector<HTMLButtonElement>('[data-act="delete"]')?.disabled).toBe(true);
  });

  it('has no add button at the cap, only 「最多 N 個」 and no empty footer', async () => {
    const { el } = await setup([tn('t1', 'A'), tn('t2', 'B')], 2);
    expect(text(el.querySelector('[data-testid="tracking-cap"]'))).toBe('最多 2 個');
    expect(el.querySelector('[data-act="add"]')).toBeNull();
    expect(el.querySelector('.foot')).toBeNull();
  });

  it('does not throw when the cap is reached by the last add', async () => {
    const { el, host, manager, settle, button, type, add } = await setup([tn('t1', 'A')], 2);
    manager.addTrackingNumber.mockResolvedValue({
      trackingNumbers: [tn('t1', 'A'), tn('t2', 'B')],
    });
    add(el).click();
    await settle();
    type('[data-testid="tracking-number"]', 'B');
    button(form(el), '新增').click();
    await settle();
    expect(host.list()).toHaveLength(2);
    expect(el.querySelector('[data-act="add"]')).toBeNull();
    expect(text(el.querySelector('[data-testid="tracking-cap"]'))).toBe('最多 2 個');
  });

  it('offers adding in the header while under the cap', async () => {
    const { el, add } = await setup([tn('t1', 'A')], 2);
    expect(el.querySelector('[data-testid="tracking-cap"]')).toBeNull();
    expect(text(add(el))).toBe('新增');
  });

  it('drops a half-typed form and a late answer when the target changes', async () => {
    const { el, host, manager, settle, button, type, add } = await setup([tn('t1', 'AAA')]);
    let release!: (v: unknown) => void;
    manager.addTrackingNumber.mockReturnValue(new Promise((r) => (release = r)));
    add(el).click();
    await settle();
    type('[data-testid="tracking-number"]', 'HALF');
    button(form(el), '新增').click();
    await settle();
    host.target.set({ case: 'orderId', value: 'o2' });
    host.list.set([tn('x1', 'OTHER')]);
    await settle();
    expect(el.querySelector('form')).toBeNull();
    expect(text(el.querySelector('[data-tracking="x1"]'))).toBe('OTHER 編輯');
    release({ trackingNumbers: [tn('t9', 'LATE')] });
    await settle();
    expect(host.emitted).toEqual([]);
    expect(el.querySelector('[data-tracking="t9"]')).toBeNull();
    // The new form starts empty.
    add(el).click();
    await settle();
    expect(el.querySelector<HTMLInputElement>('[data-testid="tracking-number"]')?.value).toBe('');
    expect(button(form(el), '新增').disabled).toBe(false);
  });

  it('names the group buy target for numbers sent from overseas', async () => {
    const { el, host, manager, settle, button, type, add } = await setup();
    host.target.set({ case: 'groupBuyId', value: 'g1' });
    await settle();
    add(el).click();
    await settle();
    type('[data-testid="tracking-number"]', 'JP1');
    button(form(el), '新增').click();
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

  describe('bare, inside a fold', () => {
    it('draws no sheet and no heading, and a quiet line when empty with 新增 under it', async () => {
      const { el, add } = await setup([], 5, true);
      expect(el.querySelector('ui-sheet')).toBeNull();
      expect(el.querySelector('h2, h3')).toBeNull();
      expect(text(el.querySelector('[data-testid="tracking-empty"]'))).toBe('還沒有追蹤號碼。');
      expect(add(el).getAttribute('aria-label')).toBe('新增追蹤號碼');
      expect(text(add(el))).toBe('新增');
      expect(add(el).closest('header')).toBeNull();
    });

    it('lists the rows with one 編輯 each, and 新增 in a last line of its own', async () => {
      const { el, add } = await setup([tn('t1', 'AAA', '黑貓'), tn('t2', 'BBB')], 5, true);
      expect(el.querySelector('ui-sheet')).toBeNull();
      expect(
        [...el.querySelectorAll('[data-tracking]')].map((r) => r.getAttribute('data-tracking')),
      ).toEqual(['t1', 't2']);
      expect(el.querySelectorAll('[data-act="edit"]')).toHaveLength(2);
      expect(text(el.querySelector('.note'))).toBe('黑貓');
      expect(add(el).parentElement?.classList).toContain('bare-add');
      expect(add(el).parentElement?.previousElementSibling?.getAttribute('data-tracking')).toBe(
        't2',
      );
    });

    it('has no 新增 while the form is open', async () => {
      const { el, settle, button } = await setup([tn('t1', 'AAA')], 5, true);
      button(el, '編輯追蹤號碼 AAA').click();
      await settle();
      expect(el.querySelector('[data-act="add"]')).toBeNull();
      expect(text(el.querySelector('form [type="submit"]'))).toBe('儲存修改');
      button(el, '取消').click();
      await settle();
      expect(el.querySelector('[data-act="add"]')).not.toBeNull();
    });

    it('has no 新增 at the cap, only 「最多 N 個」', async () => {
      const { el } = await setup([tn('a', 'A'), tn('b', 'B')], 2, true);
      expect(el.querySelector('[data-act="add"]')).toBeNull();
      expect(text(el.querySelector('[data-testid="tracking-cap"]'))).toBe('最多 2 個');
    });

    it('adds, sends on its own, emits, and puts focus on the add button that comes back', async () => {
      const { el, host, manager, settle, button, type, add } = await setup([], 5, true);
      add(el).click();
      await settle();
      expect(document.activeElement).toBe(el.querySelector('[data-testid="tracking-number"]'));
      type('[data-testid="tracking-number"]', ' TW1 ');
      button(form(el), '新增').click();
      await settle();
      expect(manager.addTrackingNumber).toHaveBeenCalledWith({
        target: { case: 'orderId', value: 'o1' },
        number: 'TW1',
        note: '',
      });
      expect(host.emitted).toHaveLength(1);
      expect(el.querySelector('form')).toBeNull();
      expect(document.activeElement).toBe(add(el));
    });

    it('cancelling an add puts focus on the add button', async () => {
      const { el, settle, button, add } = await setup([tn('t1', 'AAA')], 5, true);
      add(el).click();
      await settle();
      button(el, '取消').click();
      await settle();
      expect(document.activeElement).toBe(add(el));
    });

    it('saves an edit and puts focus back on its 編輯', async () => {
      const { el, host, manager, settle, button, type } = await setup([tn('t1', 'OLD')], 5, true);
      button(el, '編輯追蹤號碼 OLD').click();
      await settle();
      type('[data-testid="tracking-number"]', 'EDITED');
      button(form(el), '儲存修改').click();
      await settle();
      expect(manager.updateTrackingNumber).toHaveBeenCalledWith('t1', 'EDITED', '');
      expect(host.list().map((t) => t.number)).toEqual(['EDITED']);
      expect(el.querySelector('form')).toBeNull();
      expect(document.activeElement).toBe(button(el, '編輯追蹤號碼 EDITED'));
    });

    it('deletes from the edit form after the confirmation, then focuses the add button', async () => {
      const { el, host, manager, settle, button, add } = await setup([tn('t1', 'AAA')], 5, true);
      button(el, '編輯追蹤號碼 AAA').click();
      await settle();
      el.querySelector<HTMLButtonElement>('form [data-act="delete"]')?.click();
      await settle();
      button(overlay(), '刪除').click();
      await settle();
      expect(manager.deleteTrackingNumber).toHaveBeenCalledWith('t1');
      expect(host.emitted).toEqual([[]]);
      expect(document.activeElement).toBe(add(el));
    });
  });
});
