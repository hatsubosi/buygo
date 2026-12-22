import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Busy } from '../../../core/layout/busy';
import {
  AllItemsListComponent,
  type AllItemsLoader,
  type AllItemsRow,
} from './all-items-list.component';

const item = (id: string, name: string, extra: Partial<AllItemsRow> = {}): AllItemsRow => ({
  id,
  name,
  statusLabel: '草稿',
  statusTone: 'neutral',
  creator: '小明',
  count: 0,
  created: '2026/12/12',
  link: ['/manage/g', id],
  ...extra,
});

function setup(load: AllItemsLoader, noun: '團購' | '活動' = '團購') {
  TestBed.configureTestingModule({ providers: [provideRouter([])] });
  const fixture = TestBed.createComponent(AllItemsListComponent);
  fixture.componentRef.setInput('noun', noun);
  fixture.componentRef.setInput('countLabel', noun === '團購' ? '訂單數' : '報名數');
  fixture.componentRef.setInput('load', load);
  fixture.detectChanges();
  return { fixture, el: fixture.nativeElement as HTMLElement };
}

async function settle(fixture: { whenStable(): Promise<unknown>; detectChanges(): void }) {
  await fixture.whenStable();
  fixture.detectChanges();
}

const rowsOf = (el: HTMLElement) =>
  Array.from(el.querySelectorAll<HTMLAnchorElement>('[data-testid="item-row"]'));
const headsOf = (el: HTMLElement) =>
  Array.from(el.querySelectorAll('[data-testid="item-head"] span')).map((h) =>
    h.textContent?.trim(),
  );

const button = (root: ParentNode, text: string) =>
  Array.from(root.querySelectorAll('button')).find((b) => b.textContent?.trim() === text);

const typeSearch = async (el: HTMLElement, value: string) => {
  const input = el.querySelector<HTMLInputElement>('input[type="search"]')!;
  input.value = value;
  input.dispatchEvent(new Event('input'));
  await new Promise((r) => setTimeout(r, 400));
};

afterEach(() => {
  TestBed.resetTestingModule();
});

describe('AllItemsListComponent rows', () => {
  it('shows the rows in the order the loader gives them, with the link into management', async () => {
    const load = vi.fn<AllItemsLoader>(() =>
      Promise.resolve({
        rows: [
          item('a', '春酒團購', { statusLabel: '已封存', statusTone: 'neutral', count: 3 }),
          item('b', '草莓', { creator: '—', count: 0 }),
        ],
        total: 2,
      }),
    );
    const { fixture, el } = setup(load);
    await settle(fixture);
    const rows = rowsOf(el);
    expect(rows).toHaveLength(2);
    // A row opens a page: it ends in the arrow every list shares.
    expect(rows.every((r) => r.classList.contains('ui-go'))).toBe(true);
    expect(rows[0].querySelector('b')?.textContent?.trim()).toBe('春酒團購');
    expect(rows[0].textContent).toContain('已封存');
    expect(rows[0].textContent).toContain('小明，3 張訂單，2026/12/12 建立');
    expect(rows[1].textContent).toContain('—，0 張訂單');
    // The row is the link into management; the foot says so.
    expect(rows[0].tagName).toBe('A');
    expect(rows[0].getAttribute('href')).toBe('/manage/g/a');
    expect(el.textContent).toContain('顯示 2 筆，共 2 筆。點一列就進入管理。');
  });

  it('has the five columns in order, and each row carries its own line for phones', async () => {
    const { fixture, el } = setup(() => Promise.resolve({ rows: [item('a', 'x')], total: 1 }));
    await settle(fixture);
    expect(headsOf(el)).toEqual(['名稱', '狀態', '創建者', '訂單數', '建立日期']);
    // The columns repeat the line for the eye only.
    const cells = Array.from(rowsOf(el)[0].querySelectorAll('[aria-hidden="true"]'));
    expect(cells.map((c) => c.textContent?.trim())).toEqual(['小明', '0', '2026/12/12']);
  });

  it('uses the report column name for events', async () => {
    const { fixture, el } = setup(
      () => Promise.resolve({ rows: [item('e', '桌遊', { link: ['/manage/e', 'e'] })], total: 1 }),
      '活動',
    );
    await settle(fixture);
    expect(headsOf(el)[3]).toBe('報名數');
    expect(rowsOf(el)[0].getAttribute('href')).toBe('/manage/e/e');
    expect(rowsOf(el)[0].textContent).toContain('0 筆報名');
  });
});

describe('AllItemsListComponent search', () => {
  it('keeps the rows on screen while another search is read, as a read-again and not a first load', async () => {
    const load = vi.fn<AllItemsLoader>(() =>
      Promise.resolve({ rows: [item('a', '春酒')], total: 1 }),
    );
    // On the class, so the first read is watched too.
    const reread = vi.spyOn(Busy.prototype, 'reread');
    const { fixture, el } = setup(load);
    await settle(fixture);
    // The first read had nothing on screen: it is not a read-again.
    expect(reread).not.toHaveBeenCalled();
    let answer!: (value: { rows: AllItemsRow[]; total: number }) => void;
    load.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    await typeSearch(el, '春');
    fixture.detectChanges();
    expect(reread).toHaveBeenCalledTimes(1);
    expect(el.querySelector('ui-skeleton')).toBeNull();
    expect(rowsOf(el)).toHaveLength(1);
    expect(el.querySelector('.list')?.classList).toContain('ui-reread');
    answer({ rows: [item('a', '春酒')], total: 1 });
    await settle(fixture);
    reread.mockRestore();
  });

  it('waits for the typing to stop, then asks for the query from the first page', async () => {
    const load = vi.fn<AllItemsLoader>(() =>
      Promise.resolve({ rows: [item('a', '春酒')], total: 1 }),
    );
    const { fixture, el } = setup(load);
    await settle(fixture);
    expect(load).toHaveBeenCalledTimes(1);
    const input = el.querySelector<HTMLInputElement>('input[type="search"]')!;
    input.value = '  春酒  ';
    input.dispatchEvent(new Event('input'));
    expect(load).toHaveBeenCalledTimes(1);
    await new Promise((r) => setTimeout(r, 400));
    await settle(fixture);
    expect(load).toHaveBeenLastCalledWith('春酒', 20, 0);
  });

  it('has the search name, the placeholder and the foot text of the noun', async () => {
    const { el } = setup(() => Promise.resolve({ rows: [], total: 0 }), '活動');
    const input = el.querySelector<HTMLInputElement>('input[type="search"]')!;
    expect(input.getAttribute('placeholder')).toBe('搜尋活動名稱');
    expect(el.querySelector('label.ui-search')?.textContent).toContain('搜尋活動');
  });

  it('shows the empty text of the noun without a search, and the search one with 清除搜尋', async () => {
    const load = vi.fn<AllItemsLoader>(() => Promise.resolve({ rows: [], total: 0 }));
    const { fixture, el } = setup(load);
    await settle(fixture);
    expect(el.textContent).toContain('還沒有團購');
    expect(button(el, '清除搜尋')).toBeUndefined();

    await typeSearch(el, '不存在');
    await settle(fixture);
    expect(el.textContent).toContain('沒有符合條件的團購');
    expect(el.textContent).not.toContain('還沒有團購');
    load.mockResolvedValueOnce({ rows: [item('a', '春酒')], total: 1 });
    button(el, '清除搜尋')!.click();
    await settle(fixture);
    expect(load).toHaveBeenLastCalledWith('', 20, 0);
    expect(el.querySelector<HTMLInputElement>('input[type="search"]')!.value).toBe('');
    expect(rowsOf(el)).toHaveLength(1);
  });

  it('says 還沒有活動 and 沒有符合條件的活動 for events', async () => {
    const { fixture, el } = setup(() => Promise.resolve({ rows: [], total: 0 }), '活動');
    await settle(fixture);
    expect(el.textContent).toContain('還沒有活動');
    await typeSearch(el, 'x');
    await settle(fixture);
    expect(el.textContent).toContain('沒有符合條件的活動');
  });
});

describe('AllItemsListComponent paging', () => {
  it('loads more from the number of rows shown, with the query the list was read with', async () => {
    const load = vi.fn<AllItemsLoader>(() =>
      Promise.resolve({ rows: [item('a', 'A'), item('b', 'B')], total: 3 }),
    );
    const { fixture, el } = setup(load);
    await settle(fixture);
    await typeSearch(el, '春');
    await settle(fixture);
    expect(load).toHaveBeenLastCalledWith('春', 20, 0);

    load.mockResolvedValueOnce({ rows: [item('c', 'C')], total: 3 });
    button(el, '載入更多')!.click();
    await settle(fixture);
    expect(load).toHaveBeenLastCalledWith('春', 20, 2);
    expect(rowsOf(el)).toHaveLength(3);
    expect(el.textContent).toContain('顯示 3 筆，共 3 筆');
    expect(button(el, '載入更多')).toBeUndefined();
  });

  it('never lists one row twice', async () => {
    const load = vi.fn<AllItemsLoader>(() => Promise.resolve({ rows: [item('a', 'A')], total: 3 }));
    const { fixture, el } = setup(load);
    await settle(fixture);
    load.mockResolvedValueOnce({ rows: [item('a', 'A'), item('b', 'B')], total: 3 });
    button(el, '載入更多')!.click();
    await settle(fixture);
    expect(rowsOf(el)).toHaveLength(2);
  });

  it('shows the load-more error under the list and keeps the rows', async () => {
    const load = vi.fn<AllItemsLoader>(() => Promise.resolve({ rows: [item('a', 'A')], total: 2 }));
    const { fixture, el } = setup(load);
    await settle(fixture);
    load.mockRejectedValueOnce(new ConnectError('boom', Code.Internal));
    button(el, '載入更多')!.click();
    await settle(fixture);
    expect(el.querySelector('[role="alert"]')).not.toBeNull();
    expect(rowsOf(el)).toHaveLength(1);
  });
});

describe('AllItemsListComponent races and errors', () => {
  it('drops the answer of a search that a newer one replaced', async () => {
    let resolveFirst: (v: { rows: AllItemsRow[]; total: number }) => void = () => undefined;
    const load = vi
      .fn<AllItemsLoader>(() => Promise.resolve({ rows: [item('a', 'A')], total: 1 }))
      .mockImplementationOnce(() => Promise.resolve({ rows: [item('a', 'A')], total: 1 }))
      .mockImplementationOnce(
        () => new Promise<{ rows: AllItemsRow[]; total: number }>((r) => (resolveFirst = r)),
      )
      .mockImplementationOnce(() => Promise.resolve({ rows: [item('z', 'Z')], total: 1 }));
    const { fixture, el } = setup(load);
    await settle(fixture);
    await typeSearch(el, '慢');
    await typeSearch(el, '快');
    await settle(fixture);
    expect(rowsOf(el)[0]?.querySelector('b')?.textContent?.trim()).toBe('Z');
    resolveFirst({ rows: [item('a', 'A')], total: 1 });
    await settle(fixture);
    expect(rowsOf(el)[0]?.querySelector('b')?.textContent?.trim()).toBe('Z');
  });

  it('shows the error card with retry, and retry loads again', async () => {
    const load = vi.fn<AllItemsLoader>(() =>
      Promise.reject(new ConnectError('boom', Code.Internal)),
    );
    const { fixture, el } = setup(load);
    await settle(fixture);
    expect(el.textContent).toContain('讀取失敗');
    load.mockResolvedValueOnce({ rows: [item('a', 'A')], total: 1 });
    button(el, '再試一次')!.click();
    await settle(fixture);
    expect(load).toHaveBeenCalledTimes(2);
    expect(rowsOf(el)).toHaveLength(1);
  });
});
