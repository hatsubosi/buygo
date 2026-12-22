import { type ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  type RateRoundingTemplate,
  RateRoundingTemplateSchema,
  RoundingMethod,
  type SpecTemplate,
  SpecTemplateSchema,
} from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  GroupBuyService,
  type RateTemplateWrite,
  type SpecTemplateWrite,
} from '../../../core/groupbuy/groupbuy.service';
import { UiToastService } from '../../../shared/ui/toast/toast.service';
import { AdminTemplatesComponent, GONE_TEXT } from './admin-templates.component';

const jp = create(RateRoundingTemplateSchema, {
  id: 'r-jp',
  name: '日本代購（分攤報價）',
  sourceCurrency: 'JPY',
  exchangeRate: '0.215',
  rounding: { method: RoundingMethod.CEIL, digit: 0 },
});
const jp2 = create(RateRoundingTemplateSchema, {
  id: 'r-jp2',
  name: '日本代購（含運報價）',
  sourceCurrency: 'JPY',
  exchangeRate: '0.235',
  rounding: { method: RoundingMethod.CEIL, digit: 1 },
});
const kr = create(RateRoundingTemplateSchema, {
  id: 'r-kr',
  name: '韓國代購',
  sourceCurrency: 'KRW',
  exchangeRate: '0.0270',
  rounding: { method: RoundingMethod.ROUND, digit: 1 },
});
// Not sorted by anything: the page must keep the server's order.
const RATES = [kr, jp, jp2];

const cloth = create(SpecTemplateSchema, {
  id: 's-cloth',
  name: '衣服尺寸',
  specNames: ['S', 'M', 'L', 'XL'],
});
const shoes = create(SpecTemplateSchema, {
  id: 's-shoes',
  name: '鞋子尺寸（日本）',
  specNames: ['26', '23.5', '24'],
});
const SPECS = [shoes, cloth];

interface Setup {
  rates?: RateRoundingTemplate[];
  specs?: SpecTemplate[];
  rateError?: Error;
  specError?: Error;
  phone?: boolean;
  /** The lists stay pending until resolved by hand. */
  pending?: boolean;
}

async function setup({
  rates = RATES,
  specs = SPECS,
  rateError,
  specError,
  phone,
  pending,
}: Setup = {}) {
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: !!phone && query.includes('767'),
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }));
  const resolvers: {
    rate?: (v: RateRoundingTemplate[]) => void;
    spec?: (v: SpecTemplate[]) => void;
  } = {};
  const service = {
    listRateRoundingTemplates: vi.fn(() =>
      pending
        ? new Promise<RateRoundingTemplate[]>((r) => (resolvers.rate = r))
        : rateError
          ? Promise.reject(rateError)
          : Promise.resolve(rates),
    ),
    listSpecTemplates: vi.fn(() =>
      pending
        ? new Promise<SpecTemplate[]>((r) => (resolvers.spec = r))
        : specError
          ? Promise.reject(specError)
          : Promise.resolve(specs),
    ),
    createRateRoundingTemplate: vi.fn((_in: RateTemplateWrite) => Promise.resolve(jp)),
    updateRateRoundingTemplate: vi.fn((_id: string, _in: RateTemplateWrite) => Promise.resolve(jp)),
    deleteRateRoundingTemplate: vi.fn((_id: string) => Promise.resolve()),
    createSpecTemplate: vi.fn((_in: SpecTemplateWrite) => Promise.resolve(cloth)),
    updateSpecTemplate: vi.fn((_id: string, _in: SpecTemplateWrite) => Promise.resolve(cloth)),
    deleteSpecTemplate: vi.fn((_id: string) => Promise.resolve()),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([{ path: '**', children: [] }]),
      { provide: GroupBuyService, useValue: service },
    ],
  });
  // The tab of this page is the one the router is on.
  await TestBed.inject(Router).navigateByUrl('/admin/templates');
  const fixture = TestBed.createComponent(AdminTemplatesComponent);
  await settle(fixture);
  return {
    fixture,
    el: fixture.nativeElement as HTMLElement,
    service,
    resolvers,
    toast: TestBed.inject(UiToastService),
  };
}

async function settle(fixture: ComponentFixture<unknown>) {
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
}

const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]');
const section = (el: HTMLElement, kind: 'rate' | 'spec') =>
  el.querySelector<HTMLElement>(`[data-section="${kind}"]`)!;
const rateRows = (el: HTMLElement) =>
  Array.from(section(el, 'rate').querySelectorAll<HTMLElement>('button[data-template]'));
const specRows = (el: HTMLElement) =>
  Array.from(section(el, 'spec').querySelectorAll<HTMLElement>('button[data-template]'));
const nameOf = (row: Element) =>
  row.querySelector('[data-testid="template-name"]')?.textContent?.trim();
/** The row to press for a template, by its name. */
const row = (el: HTMLElement, name: string) =>
  Array.from(el.querySelectorAll<HTMLButtonElement>('button[data-template]')).find(
    (b) => nameOf(b) === name,
  )!;
/** The 新增 of a block, found by its accessible name. */
const add = (root: ParentNode, label: string) =>
  root.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`)!;
/** Press the row, then 刪除 inside its dialog: the confirm question comes up once the form has closed. */
async function askDelete(fixture: ComponentFixture<unknown>, el: HTMLElement, name: string) {
  await click(fixture, row(el, name));
  await click(fixture, button(dialog()!, '刪除'));
}
const button = (root: ParentNode, text: string) =>
  Array.from(root.querySelectorAll('button')).find((b) => b.textContent?.trim() === text);
const field = (root: ParentNode, name: string) =>
  root.querySelector<HTMLInputElement | HTMLTextAreaElement>(`[data-field="${name}"]`)!;

function type(input: HTMLInputElement | HTMLTextAreaElement, value: string) {
  input.value = value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
}

async function click(fixture: ComponentFixture<unknown>, target: HTMLElement | undefined) {
  target!.click();
  await settle(fixture);
  await settle(fixture);
}

const text = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();

afterEach(() => {
  vi.unstubAllGlobals();
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

describe('AdminTemplatesComponent: the page', () => {
  it('has the heading and the tab bar with 模板 current, between 使用者 and 公告', async () => {
    const { el } = await setup();
    expect(el.querySelector('h1')?.textContent).toBe('系統管理');
    const tabs = Array.from(el.querySelectorAll('nav[aria-label="系統管理分頁"] a'));
    expect(tabs.map((a) => a.textContent?.trim())).toEqual([
      '使用者',
      '所有團購',
      '所有活動',
      '模板',
      '公告',
    ]);
    expect(el.querySelector('[aria-current="page"]')?.textContent?.trim()).toBe('模板');
  });

  it('has the two sections, each with its own heading and 新增 button', async () => {
    const { el } = await setup();
    expect(section(el, 'rate').querySelector('h2')?.textContent).toBe('匯率進位模板');
    expect(section(el, 'spec').querySelector('h2')?.textContent).toBe('規格模板');
    expect(add(section(el, 'rate'), '新增匯率進位模板')).toBeDefined();
    expect(add(section(el, 'spec'), '新增規格模板')).toBeDefined();
  });

  it('asks the server once for each list', async () => {
    const { service } = await setup();
    expect(service.listRateRoundingTemplates).toHaveBeenCalledTimes(1);
    expect(service.listSpecTemplates).toHaveBeenCalledTimes(1);
  });
});

describe('AdminTemplatesComponent: the rate list', () => {
  it('keeps the server order and shows name, currency, rate and the rounding in words', async () => {
    const { el } = await setup();
    const rows = rateRows(el).map((r) => [
      nameOf(r),
      r.querySelector('[data-testid="template-line"]')?.textContent?.trim(),
    ]);
    expect(rows).toEqual([
      ['韓國代購', 'KRW，匯率 0.0270，四捨五入到十位'],
      ['日本代購（分攤報價）', 'JPY，匯率 0.215，無條件進位到個位'],
      ['日本代購（含運報價）', 'JPY，匯率 0.235，無條件進位到十位'],
    ]);
  });

  it('has no table: each template is one row to press, named by its own text', async () => {
    const { el } = await setup();
    expect(section(el, 'rate').querySelector('table')).toBeNull();
    expect(rateRows(el)[0].textContent).toContain('韓國代購');
    expect(rateRows(el)[0].textContent).toContain('KRW，匯率 0.0270，四捨五入到十位');
    expect(rateRows(el)[0].querySelectorAll('button')).toHaveLength(0);
    // A row opens an edit: both lists end in the arrow every list shares.
    expect(rateRows(el).every((r) => r.classList.contains('ui-go'))).toBe(true);
    expect(specRows(el).every((r) => r.classList.contains('ui-go'))).toBe(true);
  });

  it('says that a row is pressed to edit and 刪除 is inside the edit', async () => {
    const { el } = await setup();
    expect(text(el)).toContain('點一列就是編輯，刪除在編輯裡。');
  });

  it('shows user text as text, never as markup', async () => {
    const evil = create(RateRoundingTemplateSchema, {
      id: 'x',
      name: '<b>粗</b><img src=x onerror=alert(1)>',
      sourceCurrency: 'JPY',
      exchangeRate: '1',
      rounding: { method: RoundingMethod.CEIL, digit: 0 },
    });
    const { el } = await setup({ rates: [evil] });
    expect(nameOf(rateRows(el)[0])).toBe(evil.name);
    expect(el.querySelector('b')).toBeNull();
    expect(el.querySelector('img')).toBeNull();
  });

  it('says so when there are none', async () => {
    const { el } = await setup({ rates: [] });
    expect(section(el, 'rate').textContent).toContain('還沒有匯率進位模板');
    expect(rateRows(el)).toHaveLength(0);
  });
});

describe('AdminTemplatesComponent: the spec list', () => {
  it('keeps the server order and shows each name with its spec names as chips, in order', async () => {
    const { el } = await setup();
    const rows = specRows(el).map((r) => [
      nameOf(r),
      Array.from(r.querySelectorAll('[data-testid="spec-tag"]')).map((c) => c.textContent?.trim()),
    ]);
    expect(rows).toEqual([
      ['鞋子尺寸（日本）', ['26', '23.5', '24']],
      ['衣服尺寸', ['S', 'M', 'L', 'XL']],
    ]);
  });

  it('names the template in the row to press, its spec names after it', async () => {
    const { el } = await setup();
    expect(nameOf(specRows(el)[1])).toBe('衣服尺寸');
    expect(specRows(el)[1].querySelectorAll('[data-testid="spec-tag"]')).toHaveLength(4);
  });

  it('shows spec names as text, never as markup', async () => {
    const evil = create(SpecTemplateSchema, { id: 'x', name: 'a', specNames: ['<i>斜</i>'] });
    const { el } = await setup({ specs: [evil] });
    expect(specRows(el)[0].querySelector('[data-testid="spec-tag"]')?.textContent).toBe(
      '<i>斜</i>',
    );
    expect(el.querySelector('i')).toBeNull();
  });

  it('says so when there are none', async () => {
    const { el } = await setup({ specs: [] });
    expect(section(el, 'spec').textContent).toContain('還沒有規格模板');
  });
});

describe('AdminTemplatesComponent: loading and failing, each list on its own', () => {
  it('shows a skeleton in each section until its own list arrives', async () => {
    const { fixture, el, resolvers } = await setup({ pending: true });
    expect(section(el, 'rate').querySelector('ui-skeleton')).not.toBeNull();
    expect(section(el, 'spec').querySelector('ui-skeleton')).not.toBeNull();
    resolvers.spec!(SPECS);
    await settle(fixture);
    expect(section(el, 'spec').querySelector('ui-skeleton')).toBeNull();
    expect(specRows(el)).toHaveLength(2);
    expect(section(el, 'rate').querySelector('ui-skeleton')).not.toBeNull();
    resolvers.rate!(RATES);
    await settle(fixture);
    expect(rateRows(el)).toHaveLength(3);
  });

  it('shows the error card in the rate section only when only the rate list fails', async () => {
    const { el } = await setup({ rateError: new ConnectError('資料庫忙碌', Code.Internal) });
    expect(section(el, 'rate').textContent).toContain('讀取失敗');
    expect(section(el, 'rate').textContent).toContain('資料庫忙碌');
    expect(section(el, 'spec').textContent).not.toContain('讀取失敗');
    expect(specRows(el)).toHaveLength(2);
    // The failed section keeps its 新增 button off the list state, and the heading stays.
    expect(section(el, 'rate').querySelector('h2')?.textContent).toBe('匯率進位模板');
  });

  it('shows the error card in the spec section only when only the spec list fails', async () => {
    const { el } = await setup({ specError: new ConnectError('boom', Code.Unavailable) });
    expect(section(el, 'spec').textContent).toContain('讀取失敗');
    expect(section(el, 'rate').textContent).not.toContain('讀取失敗');
    expect(rateRows(el)).toHaveLength(3);
  });

  it('retries only the section that failed', async () => {
    const { fixture, el, service } = await setup({
      specError: new ConnectError('boom', Code.Internal),
    });
    service.listSpecTemplates.mockResolvedValueOnce(SPECS);
    await click(fixture, button(section(el, 'spec'), '再試一次'));
    expect(service.listSpecTemplates).toHaveBeenCalledTimes(2);
    expect(service.listRateRoundingTemplates).toHaveBeenCalledTimes(1);
    expect(specRows(el)).toHaveLength(2);
    expect(section(el, 'spec').textContent).not.toContain('讀取失敗');
  });

  it('can still add to a section whose list failed', async () => {
    const { fixture, el } = await setup({ rateError: new ConnectError('boom', Code.Internal) });
    await click(fixture, add(section(el, 'rate'), '新增匯率進位模板'));
    expect(dialog()?.textContent).toContain('新增匯率進位模板');
  });
});

describe('AdminTemplatesComponent: create a rate template', () => {
  async function fillAndSend(fixture: ComponentFixture<unknown>) {
    type(field(dialog()!, 'name'), ' 新模板 ');
    type(field(dialog()!, 'exchangeRate'), '0.2150');
    await click(fixture, button(dialog()!, '新增'));
  }

  it('opens the form, sends it, reloads only the rate list from the server and says so', async () => {
    const { fixture, el, service, toast } = await setup();
    await click(fixture, add(el, '新增匯率進位模板'));
    expect(dialog()?.querySelector('h3')?.textContent).toBe('新增匯率進位模板');
    service.listRateRoundingTemplates.mockResolvedValueOnce([...RATES, jp]);
    await fillAndSend(fixture);
    expect(service.createRateRoundingTemplate).toHaveBeenCalledWith({
      name: '新模板',
      sourceCurrency: 'JPY',
      exchangeRate: '0.2150',
      rounding: { method: RoundingMethod.CEIL, digit: 0 },
    });
    expect(service.listRateRoundingTemplates).toHaveBeenCalledTimes(2);
    expect(service.listSpecTemplates).toHaveBeenCalledTimes(1);
    expect(rateRows(el)).toHaveLength(4);
    expect(toast.current()?.message).toBe('已新增');
    expect(dialog()).toBeNull();
  });

  it('keeps the dialog and the input when the server fails, and does not reload or toast', async () => {
    const { fixture, el, service, toast } = await setup();
    service.createRateRoundingTemplate.mockRejectedValueOnce(
      new ConnectError('boom', Code.Unavailable),
    );
    await click(fixture, add(el, '新增匯率進位模板'));
    await fillAndSend(fixture);
    expect(dialog()?.querySelector('[role="alert"]')?.textContent).toContain(
      '連不上伺服器，請再試一次',
    );
    expect(field(dialog()!, 'name').value).toBe(' 新模板 ');
    expect(field(dialog()!, 'exchangeRate').value).toBe('0.2150');
    expect(service.listRateRoundingTemplates).toHaveBeenCalledTimes(1);
    expect(toast.current()).toBeNull();
  });

  it("shows the server's own sentence for a refused field", async () => {
    const { fixture, el, service } = await setup();
    service.createRateRoundingTemplate.mockRejectedValueOnce(
      new ConnectError('exchange_rate 必須大於 0', Code.InvalidArgument),
    );
    await click(fixture, add(el, '新增匯率進位模板'));
    await fillAndSend(fixture);
    expect(dialog()?.querySelector('[role="alert"]')?.textContent).toContain(
      'exchange_rate 必須大於 0',
    );
  });

  it('says only a sysadmin may, when the server refuses the role', async () => {
    const { fixture, el, service } = await setup();
    service.createRateRoundingTemplate.mockRejectedValueOnce(
      new ConnectError('no', Code.PermissionDenied),
    );
    await click(fixture, add(el, '新增匯率進位模板'));
    await fillAndSend(fixture);
    expect(dialog()?.querySelector('[role="alert"]')?.textContent).toContain(
      '只有系統管理員可以這樣做',
    );
  });

  it('is a bottom sheet on phones', async () => {
    const { fixture, el } = await setup({ phone: true });
    await click(fixture, add(el, '新增匯率進位模板'));
    expect(document.querySelector('ui-dialog-frame')?.classList.contains('ui-dialog--sheet')).toBe(
      true,
    );
  });

  it('is a plain dialog on wide screens', async () => {
    const { fixture, el } = await setup();
    await click(fixture, add(el, '新增匯率進位模板'));
    expect(document.querySelector('ui-dialog-frame')?.classList.contains('ui-dialog--sheet')).toBe(
      false,
    );
  });
});

describe('AdminTemplatesComponent: edit a rate template', () => {
  it('opens prefilled, saves under its id, reloads the rate list and says so', async () => {
    const { fixture, el, service, toast } = await setup();
    await click(fixture, row(el, '日本代購（含運報價）'));
    const d = dialog()!;
    expect(d.querySelector('h3')?.textContent).toBe('編輯匯率進位模板');
    expect(field(d, 'name').value).toBe('日本代購（含運報價）');
    expect(field(d, 'sourceCurrency').value).toBe('JPY');
    expect(field(d, 'exchangeRate').value).toBe('0.235');
    expect(
      (field(d, 'digit') as unknown as HTMLSelectElement).selectedOptions[0].textContent?.trim(),
    ).toBe('十位');
    type(field(d, 'exchangeRate'), '0.2400');
    await click(fixture, button(d, '儲存'));
    expect(service.updateRateRoundingTemplate).toHaveBeenCalledWith('r-jp2', {
      name: '日本代購（含運報價）',
      sourceCurrency: 'JPY',
      exchangeRate: '0.2400',
      rounding: { method: RoundingMethod.CEIL, digit: 1 },
    });
    expect(service.listRateRoundingTemplates).toHaveBeenCalledTimes(2);
    expect(toast.current()?.message).toBe('已儲存');
    expect(dialog()).toBeNull();
  });

  it('says it is gone when someone deleted it meanwhile, keeps the input and reloads', async () => {
    const { fixture, el, service } = await setup();
    service.updateRateRoundingTemplate.mockRejectedValueOnce(new ConnectError('x', Code.NotFound));
    service.listRateRoundingTemplates.mockResolvedValueOnce([jp, jp2]);
    await click(fixture, row(el, '韓國代購'));
    type(field(dialog()!, 'name'), '韓國代購 改');
    await click(fixture, button(dialog()!, '儲存'));
    expect(dialog()?.querySelector('[role="alert"]')?.textContent).toContain(GONE_TEXT);
    expect(field(dialog()!, 'name').value).toBe('韓國代購 改');
    expect(rateRows(el)).toHaveLength(2);
  });
});

describe('AdminTemplatesComponent: create and edit a spec template', () => {
  it('creates with the names in the typed order, reloads only the spec list, and says so', async () => {
    const { fixture, el, service, toast } = await setup();
    await click(fixture, add(el, '新增規格模板'));
    expect(dialog()?.querySelector('h3')?.textContent).toBe('新增規格模板');
    type(field(dialog()!, 'name'), ' 顏色 ');
    type(field(dialog()!, 'specNames'), '黑\n白\n\n 灰 ');
    await click(fixture, button(dialog()!, '新增'));
    expect(service.createSpecTemplate).toHaveBeenCalledWith({
      name: '顏色',
      specNames: ['黑', '白', '灰'],
    });
    expect(service.listSpecTemplates).toHaveBeenCalledTimes(2);
    expect(service.listRateRoundingTemplates).toHaveBeenCalledTimes(1);
    expect(toast.current()?.message).toBe('已新增');
    expect(dialog()).toBeNull();
  });

  it('edits prefilled with one name per line, and saves under its id', async () => {
    const { fixture, el, service, toast } = await setup();
    await click(fixture, row(el, '鞋子尺寸（日本）'));
    expect(field(dialog()!, 'specNames').value).toBe('26\n23.5\n24');
    type(field(dialog()!, 'specNames'), '26\n23.5\n24\n24.5');
    await click(fixture, button(dialog()!, '儲存'));
    expect(service.updateSpecTemplate).toHaveBeenCalledWith('s-shoes', {
      name: '鞋子尺寸（日本）',
      specNames: ['26', '23.5', '24', '24.5'],
    });
    expect(toast.current()?.message).toBe('已儲存');
  });

  it('keeps the dialog and the input when the server fails', async () => {
    const { fixture, el, service, toast } = await setup();
    service.createSpecTemplate.mockRejectedValueOnce(
      new ConnectError('規格名稱「S」重複', Code.InvalidArgument),
    );
    await click(fixture, add(el, '新增規格模板'));
    type(field(dialog()!, 'name'), '顏色');
    type(field(dialog()!, 'specNames'), '黑\n白');
    await click(fixture, button(dialog()!, '新增'));
    expect(dialog()?.querySelector('[role="alert"]')?.textContent).toContain('規格名稱「S」重複');
    expect(field(dialog()!, 'specNames').value).toBe('黑\n白');
    expect(toast.current()).toBeNull();
    expect(service.listSpecTemplates).toHaveBeenCalledTimes(1);
  });

  it('says it is gone when someone deleted it meanwhile', async () => {
    const { fixture, el, service } = await setup();
    service.updateSpecTemplate.mockRejectedValueOnce(new ConnectError('x', Code.NotFound));
    service.listSpecTemplates.mockResolvedValueOnce([cloth]);
    await click(fixture, row(el, '鞋子尺寸（日本）'));
    await click(fixture, button(dialog()!, '儲存'));
    expect(dialog()?.querySelector('[role="alert"]')?.textContent).toContain(GONE_TEXT);
    expect(specRows(el)).toHaveLength(1);
  });

  it('is a bottom sheet on phones', async () => {
    const { fixture, el } = await setup({ phone: true });
    await click(fixture, row(el, '衣服尺寸'));
    expect(document.querySelector('ui-dialog-frame')?.classList.contains('ui-dialog--sheet')).toBe(
      true,
    );
  });
});

describe('AdminTemplatesComponent: delete', () => {
  it('is not on the form that adds, only on the one that edits', async () => {
    const { fixture, el } = await setup();
    await click(fixture, add(el, '新增匯率進位模板'));
    expect(button(dialog()!, '刪除')).toBeUndefined();
    await click(fixture, button(dialog()!, '取消'));
    await click(fixture, row(el, '韓國代購'));
    expect(button(dialog()!, '刪除')).toBeDefined();
  });

  it('asks first: the action as the title, the consequence, focus on 取消, a danger 刪除', async () => {
    const { fixture, el, service } = await setup();
    await askDelete(fixture, el, '韓國代購');
    const d = dialog()!;
    expect(d.querySelector('h3')?.textContent).toBe('刪除這個模板？');
    expect(d.textContent).toContain('無法復原');
    expect(d.textContent).toContain('團購');
    expect(d.textContent).toContain('不受影響');
    expect(d.querySelector('button.ui-btn--danger')?.textContent?.trim()).toBe('刪除');
    expect(document.activeElement?.textContent?.trim()).toBe('取消');
    await click(fixture, button(d, '取消'));
    expect(dialog()).toBeNull();
    expect(service.deleteRateRoundingTemplate).not.toHaveBeenCalled();
    expect(service.listRateRoundingTemplates).toHaveBeenCalledTimes(1);
  });

  it('says products, not group buys, for a spec template', async () => {
    const { fixture, el } = await setup();
    await askDelete(fixture, el, '衣服尺寸');
    expect(dialog()?.textContent).toContain('商品');
    expect(dialog()?.textContent).toContain('不受影響');
    expect(dialog()?.textContent).not.toContain('團購');
  });

  it('deletes a rate template by id, reloads that list and says so', async () => {
    const { fixture, el, service, toast } = await setup();
    await askDelete(fixture, el, '日本代購（分攤報價）');
    service.listRateRoundingTemplates.mockResolvedValueOnce([kr, jp2]);
    await click(fixture, button(dialog()!, '刪除'));
    expect(service.deleteRateRoundingTemplate).toHaveBeenCalledWith('r-jp');
    expect(service.listRateRoundingTemplates).toHaveBeenCalledTimes(2);
    expect(service.listSpecTemplates).toHaveBeenCalledTimes(1);
    expect(rateRows(el)).toHaveLength(2);
    expect(toast.current()?.message).toBe('已刪除');
    expect(dialog()).toBeNull();
  });

  it('deletes a spec template by id and reloads the spec list', async () => {
    const { fixture, el, service, toast } = await setup();
    await askDelete(fixture, el, '衣服尺寸');
    service.listSpecTemplates.mockResolvedValueOnce([shoes]);
    await click(fixture, button(dialog()!, '刪除'));
    expect(service.deleteSpecTemplate).toHaveBeenCalledWith('s-cloth');
    expect(service.listSpecTemplates).toHaveBeenCalledTimes(2);
    expect(specRows(el)).toHaveLength(1);
    expect(toast.current()?.message).toBe('已刪除');
  });

  it('says it is gone when it was already deleted, and reloads', async () => {
    const { fixture, el, service, toast } = await setup();
    await askDelete(fixture, el, '韓國代購');
    service.deleteRateRoundingTemplate.mockRejectedValueOnce(new ConnectError('x', Code.NotFound));
    service.listRateRoundingTemplates.mockResolvedValueOnce([jp, jp2]);
    await click(fixture, button(dialog()!, '刪除'));
    expect(dialog()?.textContent).toContain(GONE_TEXT);
    expect(service.listRateRoundingTemplates).toHaveBeenCalledTimes(2);
    expect(rateRows(el)).toHaveLength(2);
    expect(toast.current()).toBeNull();
  });

  it('keeps the dialog open with the sentence when the server fails', async () => {
    const { fixture, el, service } = await setup();
    await askDelete(fixture, el, '衣服尺寸');
    service.deleteSpecTemplate.mockRejectedValueOnce(new ConnectError('boom', Code.Unavailable));
    await click(fixture, button(dialog()!, '刪除'));
    expect(dialog()?.textContent).toContain('連不上伺服器，請再試一次');
    expect(specRows(el)).toHaveLength(2);
  });
});
