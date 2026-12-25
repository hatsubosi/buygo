import { TestBed } from '@angular/core/testing';
import { create, type MessageInitShape } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { of } from 'rxjs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { LifecycleStatus, UserRefSchema } from '../../../../core/api/gen/buygo/v1/common_pb';
import { GroupBuySchema } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyService, type ListedVip } from '../../../../core/groupbuy/groupbuy.service';
import { FavoritesService } from '../../../../core/user/favorites.service';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import type { FavoritesDialogData } from './favorites-dialog';
import { VipsSectionComponent } from './vips-section';
import type { UiConfirmData } from '../../../../shared/ui/dialog/confirm-dialog';

const MIA = create(UserRefSchema, { id: 'u-mia', displayName: 'Mia' });
const HUA = create(UserRefSchema, { id: 'u-hua', displayName: '阿華' });

/** The value, or a failed test when it is missing. */
function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

async function setup(
  extra: MessageInitShape<typeof GroupBuySchema> = {},
  vips: ListedVip[] = [MIA],
) {
  const gb = create(GroupBuySchema, {
    id: 'g1',
    isCreator: true,
    canManage: true,
    effectiveStatus: LifecycleStatus.OPEN,
    vipExchangeRate: '0.2',
    ...extra,
  });
  const groupBuys = {
    listVips: vi.fn().mockResolvedValue(vips),
    setVipRate: vi.fn().mockResolvedValue(gb),
    addVip: vi.fn().mockResolvedValue(undefined),
    removeVip: vi.fn().mockResolvedValue(undefined),
    addVipsFromFavorites: vi.fn().mockResolvedValue(undefined),
  };
  const favorites = {
    listVips: vi.fn().mockResolvedValue([HUA]),
    addVip: vi.fn().mockResolvedValue(undefined),
    removeVip: vi.fn().mockResolvedValue(undefined),
  };
  const opened: unknown[] = [];
  const dialog = {
    open: vi.fn((_: unknown, options: { data: unknown }) => {
      opened.push(options.data);
      return { closed: of(true) };
    }),
  };
  const toast = { show: vi.fn() };
  TestBed.configureTestingModule({
    providers: [
      { provide: GroupBuyService, useValue: groupBuys },
      { provide: FavoritesService, useValue: favorites },
      { provide: UiDialog, useValue: dialog },
      { provide: UiToastService, useValue: toast },
    ],
  });
  const fixture = TestBed.createComponent(VipsSectionComponent);
  fixture.componentRef.setInput('groupBuy', gb);
  const changed = vi.fn();
  fixture.componentInstance.changed.subscribe(changed);
  const el = fixture.nativeElement as HTMLElement;
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
  };
  await settle();
  const button = (label: string) =>
    Array.from(el.querySelectorAll('button')).find((b) => b.textContent?.trim() === label);
  const click = async (label: string) => {
    const b = button(label);
    if (!b) throw new Error(`no button: ${label}`);
    b.click();
    await settle();
  };
  const type = async (testid: string, value: string) => {
    const input = el.querySelector<HTMLInputElement>(`[data-testid="${testid}"]`);
    if (!input) throw new Error(`no ${testid}`);
    input.value = value;
    input.dispatchEvent(new Event('input'));
    await settle();
  };
  const rows = () =>
    [...el.querySelectorAll('[data-testid="vip-row"] strong')].map((n) => n.textContent);
  return { el, groupBuys, favorites, opened, toast, changed, button, click, type, rows, settle };
}

afterEach(() => TestBed.resetTestingModule());

// VP-07: the creator edits, a manager only reads.
describe('VipsSectionComponent', () => {
  it('runs the sentence about repricing on without a space before 「費用與獲利」', async () => {
    const { el } = await setup();
    expect(el.querySelector('p.hint')?.textContent).toContain(
      '（要套用請在「費用與獲利」重新計價）',
    );
  });

  const intro = (el: HTMLElement) =>
    el.querySelector('p.hint')?.textContent?.replace(/\s+/g, ' ').trim();
  const WHO = '名單上的人用 VIP 匯率算價格，其他成員看不到。';

  it.each([
    [
      'the creator',
      {},
      '改了之後，逐項定價的已下單明細單價不變（要套用請在「費用與獲利」重新計價），整單結算的訂單金額會跟著改。',
    ],
    ['a manager', { isCreator: false }, 'VIP 匯率與名單只有創建者能改。'],
    [
      'the creator of an archived group buy',
      { effectiveStatus: LifecycleStatus.ARCHIVED },
      '已封存。要再修改就先在「狀態與截止」還原成已截止。',
    ],
    [
      'a manager of an archived group buy',
      { isCreator: false, effectiveStatus: LifecycleStatus.ARCHIVED },
      'VIP 匯率與名單只有創建者能改。',
    ],
  ])('tells %s what a change does, or why none can be made', async (_, gb, second) => {
    const { el } = await setup(gb);
    expect(intro(el)).toBe(WHO + second);
  });

  it('lets a manager read the rate and the list, with nothing to edit', async () => {
    const t = await setup({ isCreator: false });
    expect(t.el.querySelector('[data-testid="vip-rate-text"]')?.textContent).toContain('0.2');
    expect(t.rows()).toEqual(['Mia']);
    expect(t.el.querySelectorAll('button, input')).toHaveLength(0);
    expect(t.el.querySelector('[data-testid="star-hint"]')).toBeNull();
    expect(t.favorites.listVips).not.toHaveBeenCalled();
  });

  it('offers no removal of a deleted user who has an order', async () => {
    const gone = create(UserRefSchema, { id: 'u-gone', displayName: '已刪除的使用者' });
    const t = await setup({}, [MIA, { ...gone, deleted: true }]);
    const rows = [...t.el.querySelectorAll('[data-testid="vip-row"]')].map(
      (r) => r.querySelectorAll('button').length,
    );
    expect(rows).toEqual([2, 0]);
  });

  it('goes by the deleted mark, never by what someone is called', async () => {
    const namesake = create(UserRefSchema, { id: 'u-live', displayName: '已刪除的使用者' });
    const gone = create(UserRefSchema, { id: 'u-gone', displayName: '阿華' });
    const t = await setup({}, [namesake, { ...gone, deleted: true }]);
    const rows = [...t.el.querySelectorAll('[data-testid="vip-row"]')].map(
      (r) => r.querySelectorAll('button').length,
    );
    expect(rows).toEqual([2, 0]);
  });

  it('keeps each button level with its input when an error shows under it', async () => {
    const t = await setup();
    const rows = [...t.el.querySelectorAll<HTMLElement>('.adds > .field-row')];
    expect(rows).toHaveLength(2);
    for (const row of rows) {
      // From the top, so a line under the input does not move the button.
      expect(getComputedStyle(row).alignItems).toBe('flex-start');
      const button = must(row.querySelector('button'));
      expect(getComputedStyle(button).marginTop).toBe('27.6px');
      // A label on two lines would put the input lower than that.
      expect(getComputedStyle(row).getPropertyValue('--ui-field-name-wrap').trim()).toBe('nowrap');
      // Both may be narrower than the label on one line, so the row stays in its panel.
      expect(getComputedStyle(row).minWidth).toBe('0px');
      expect(getComputedStyle(must(row.querySelector('ui-field'))).minWidth).toBe('0px');
    }
    expect(t.el.textContent).toContain('對方在「個人」頁看得到自己的使用者 ID。');
  });

  it('offers no edit on an archived group buy', async () => {
    const t = await setup({ effectiveStatus: LifecycleStatus.ARCHIVED });
    expect(t.rows()).toEqual(['Mia']);
    expect(t.el.querySelectorAll('button, input')).toHaveLength(0);
  });

  it('saves a rate, clears it with an empty field and refuses a bad one', async () => {
    const t = await setup();
    expect(t.el.querySelector<HTMLInputElement>('[data-testid="vip-rate"]')?.value).toBe('0.2');
    for (const bad of ['0', 'abc', '0,2']) {
      await t.type('vip-rate', bad);
      await t.click('儲存 VIP 匯率');
      expect(t.el.textContent).toContain('VIP 匯率要是大於 0 的數字');
    }
    expect(t.groupBuys.setVipRate).not.toHaveBeenCalled();
    await t.type('vip-rate', ' 0.18 ');
    await t.click('儲存 VIP 匯率');
    expect(t.groupBuys.setVipRate).toHaveBeenLastCalledWith('g1', '0.18');
    await t.type('vip-rate', '');
    await t.click('儲存 VIP 匯率');
    expect(t.groupBuys.setVipRate).toHaveBeenLastCalledWith('g1', '');
    expect(t.changed).toHaveBeenCalledTimes(2);
  });

  it('adds by user ID, says who was not found, and removes', async () => {
    const t = await setup();
    await t.click('加入');
    expect(t.el.textContent).toContain('請貼上使用者 ID');
    t.groupBuys.addVip.mockRejectedValueOnce(new ConnectError('', Code.NotFound));
    await t.type('vip-user-id', 'nobody');
    await t.click('加入');
    expect(t.el.textContent).toContain('找不到這位使用者');
    await t.type('vip-user-id', ' U-HUA ');
    await t.click('加入');
    expect(t.groupBuys.addVip).toHaveBeenLastCalledWith('g1', 'u-hua');
    expect(t.groupBuys.listVips).toHaveBeenCalledTimes(2);

    await t.click('移除');
    await (t.opened[0] as UiConfirmData).run?.();
    expect(t.groupBuys.removeVip).toHaveBeenCalledWith('g1', 'u-mia');
  });

  it('keeps the favourite VIPs: the star and adding from them', async () => {
    const t = await setup();
    const hint = t.el.querySelector('[data-testid="star-hint"]');
    expect(hint?.textContent?.trim()).toBe('按星星記成常用 VIP，開新團購時會自動帶入。');
    expect(hint?.classList).toContain('hint');
    expect(hint?.previousElementSibling?.querySelector('.star')).not.toBeNull();
    t.el.querySelector<HTMLButtonElement>('.star')?.click();
    await t.settle();
    expect(t.favorites.addVip).toHaveBeenCalledWith('u-mia');
    await t.click('從常用 VIP 加入');
    const data = t.opened[0] as FavoritesDialogData;
    expect(data.favorites).toEqual([HUA]);
    expect(data.alreadyIn.has('u-mia')).toBe(true);
    await data.add(['u-hua']);
    expect(t.groupBuys.addVipsFromFavorites).toHaveBeenCalledWith('g1', ['u-hua']);
    await data.removeFavorite('u-hua');
    expect(t.favorites.removeVip).toHaveBeenCalledWith('u-hua');
  });
});
