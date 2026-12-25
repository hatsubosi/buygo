import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { create, type MessageInitShape } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { of } from 'rxjs';
import { describe, expect, it, vi } from 'vitest';

import {
  ContactPlatform,
  ErrorDetailSchema,
  LifecycleStatus,
} from '../../core/api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  PricingMode,
  ProposalSchema,
  ProposalStatus,
  ProxyFeeKind,
  type Proposal,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import { ProposalFormPageComponent } from './proposal-form-page.component';

function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

const proposal = (o: MessageInitShape<typeof ProposalSchema> = {}): Proposal =>
  create(ProposalSchema, {
    id: 'p1',
    name: '限定玩偶',
    specName: '紅',
    url: 'https://shop.example.com/1',
    priceOriginal: '12800',
    quantity: 3,
    note: '要盒子',
    status: ProposalStatus.PENDING,
    ...(o as object),
  });

async function setup(
  o: {
    status?: LifecycleStatus;
    open?: boolean;
    notice?: string;
    hasContact?: boolean;
    noticeAgreed?: boolean;
    proposalId?: string;
    proposals?: Proposal[];
    pricingMode?: PricingMode;
    vip?: boolean;
  } = {},
) {
  const status = o.status ?? LifecycleStatus.OPEN;
  const groupBuys = {
    getGroupBuy: vi.fn().mockResolvedValue({
      groupBuy: create(GroupBuySchema, {
        id: 'g1',
        status,
        effectiveStatus: status,
        viewerIsVip: !!o.vip,
        vipExchangeRate: o.vip ? '0.05' : '',
        settings: {
          title: '東京代購',
          sourceCurrency: 'JPY',
          exchangeRate: '0.055',
          pricingMode: o.pricingMode ?? PricingMode.PER_ITEM,
          noticeText: o.notice ?? '',
          proxy: {
            proposalsOpen: o.open ?? true,
            feeKind: ProxyFeeKind.PERCENT,
            feePercent: '3',
          },
        },
      }),
      products: [],
    }),
    getMyGroupBuyOrder: vi.fn().mockResolvedValue(undefined),
    getMyOrders: vi.fn().mockResolvedValue({ orders: [] }),
    listMyProposals: vi.fn().mockResolvedValue({
      proposals: o.proposals ?? [],
      total: (o.proposals ?? []).length,
      hasContact: o.hasContact ?? true,
      noticeAgreed: o.noticeAgreed ?? false,
    }),
    proposeProduct: vi.fn().mockResolvedValue(undefined),
    updateMyProposal: vi.fn().mockResolvedValue(undefined),
  };
  const toast = { show: vi.fn(), error: vi.fn() };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: GroupBuyService, useValue: groupBuys },
      { provide: UiToastService, useValue: toast },
      {
        provide: AuthService,
        useValue: {
          whenReady: () => Promise.resolve(),
          isAuthenticated: () => true,
          user: () => ({ id: 'u1' }),
        },
      },
      {
        provide: ActivatedRoute,
        useValue: {
          paramMap: of(
            convertToParamMap(o.proposalId ? { id: 'g1', proposalId: o.proposalId } : { id: 'g1' }),
          ),
        },
      },
    ],
  });
  const navigate = vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
  const fixture = TestBed.createComponent(ProposalFormPageComponent);
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
  };
  await settle();
  const el = fixture.nativeElement as HTMLElement;
  const input = (field: string) =>
    must(el.querySelector<HTMLInputElement>(`[data-field="${field}"]`));
  const type = async (field: string, value: string) => {
    const control = input(field);
    control.value = value;
    control.dispatchEvent(new Event(control.tagName === 'SELECT' ? 'change' : 'input'));
    await settle();
  };
  const send = async () => {
    must([...el.querySelectorAll('button')].find((b) => b.textContent?.trim() === '送出')).click();
    await settle();
  };
  const fillIn = async () => {
    await type('url', 'https://shop.example.com/9');
    await type('name', ' 玩偶 ');
    await type('price', '12,800');
    await type('quantity', '2');
  };
  return { el, settle, groupBuys, navigate, toast, input, type, send, fillIn };
}

const errors = (el: HTMLElement) =>
  [...el.querySelectorAll('.ui-field__error')].map((e) => e.textContent?.trim());

describe('ProposalFormPageComponent, a new proposal', () => {
  it('names the currency, says the fee and asks for no contact or notice it has', async () => {
    const t = await setup({ notice: '請先付款', noticeAgreed: true });
    expect(t.el.textContent).toContain('原始價格（JPY）');
    expect(t.el.textContent).toContain('提出的商品另收商品金額 3% 的代購費');
    expect(t.el.querySelector('ui-contact-fields')).toBeNull();
    expect(t.el.textContent).not.toContain('請先付款');
  });

  it('sends the trimmed fields, without a contact, and goes back to the list', async () => {
    const t = await setup();
    await t.fillIn();
    await t.send();
    expect(t.groupBuys.proposeProduct).toHaveBeenCalledWith(
      'g1',
      {
        url: 'https://shop.example.com/9',
        name: '玩偶',
        specName: '',
        priceOriginal: '12800',
        quantity: 2,
        note: '',
      },
      undefined,
      false,
    );
    expect(t.toast.show).toHaveBeenCalledWith('已送出，等主辦人審核');
    expect(t.navigate).toHaveBeenCalledWith(['/g', 'g1', 'proposals']);
  });

  it('shows what is wrong, focuses the first of it and sends nothing', async () => {
    const t = await setup();
    await t.type('url', 'http://a.example');
    await t.type('quantity', '0');
    await t.send();
    expect(errors(t.el)).toEqual([
      '請填 https:// 開頭的網址',
      '請填寫名稱',
      '請填寫原始價格',
      '請填 1 到 100,000 的整數',
    ]);
    await new Promise((r) => setTimeout(r));
    expect(t.input('url').getAttribute('aria-invalid')).toBe('true');
    expect(t.groupBuys.proposeProduct).not.toHaveBeenCalled();
  });

  it('asks for the contact when there is none, and sends it', async () => {
    const t = await setup({ hasContact: false });
    await t.fillIn();
    await t.send();
    expect(t.groupBuys.proposeProduct).not.toHaveBeenCalled();
    expect(errors(t.el)).toEqual(['請選擇聯絡方式', '請填寫 ID']);
    const platform = t.input('platform') as unknown as HTMLSelectElement;
    platform.selectedIndex = 1;
    platform.dispatchEvent(new Event('change'));
    await t.type('handle', ' ming ');
    await t.send();
    expect(t.groupBuys.proposeProduct).toHaveBeenCalledWith(
      'g1',
      expect.anything(),
      { platform: ContactPlatform.LINE, handle: 'ming', note: '' },
      false,
    );
  });

  it('asks to agree to a notice not yet agreed to, and sends the agreement', async () => {
    const t = await setup({ notice: '請先付款' });
    expect(t.el.textContent).toContain('請先付款');
    await t.fillIn();
    await t.send();
    expect(t.groupBuys.proposeProduct).not.toHaveBeenCalled();
    expect(t.el.textContent).toContain('請先閱讀並同意注意事項');
    const box = t.input('notice');
    box.checked = true;
    box.dispatchEvent(new Event('change'));
    await t.settle();
    await t.send();
    expect(t.groupBuys.proposeProduct).toHaveBeenCalledWith(
      'g1',
      expect.anything(),
      undefined,
      true,
    );
  });

  it.each([
    [Code.FailedPrecondition, 'failed precondition: 團購目前沒有開放提出', '團購目前沒有開放提出'],
    [
      Code.ResourceExhausted,
      'resource exhausted: 待審核的提出最多 20 筆',
      '待審核的提出最多 20 筆',
    ],
    [
      Code.ResourceExhausted,
      'resource exhausted: 每人在一個團購最多提出 100 筆',
      '每人在一個團購最多提出 100 筆',
    ],
    [Code.Unavailable, 'down', '連不上伺服器，請再試一次'],
  ])(
    'shows in words why it was refused (%s %s) and keeps what was typed',
    async (code, raw, text) => {
      const t = await setup();
      t.groupBuys.proposeProduct.mockRejectedValue(new ConnectError(raw, code));
      await t.fillIn();
      await t.send();
      expect(t.el.querySelector('ui-alert')?.textContent?.trim()).toBe(text);
      expect(t.input('price').value).toBe('12,800');
      expect(t.navigate).not.toHaveBeenCalled();
    },
  );

  it('shows the notice when the server asks for the agreement', async () => {
    const t = await setup({ notice: '請先付款', noticeAgreed: true });
    t.groupBuys.proposeProduct.mockRejectedValue(
      new ConnectError(
        'invalid argument: 請先閱讀並同意注意事項',
        Code.InvalidArgument,
        undefined,
        [{ desc: ErrorDetailSchema, value: { reason: 'NOTICE_REQUIRED' } }],
      ),
    );
    await t.fillIn();
    await t.send();
    expect(t.el.querySelector('input[type="checkbox"]')).not.toBeNull();
    expect(t.el.textContent).toContain('請先付款');
  });

  it.each([
    ['closed', { status: LifecycleStatus.CLOSED }],
    ['switched off', { open: false }],
  ])('has no form when the group buy is %s', async (_, o) => {
    const t = await setup(o);
    expect(t.el.querySelector('form')).toBeNull();
    expect(t.el.textContent).toContain('這個團購目前不能提出商品');
  });

  const refusal = async (t: Awaited<ReturnType<typeof setup>>, err: ConnectError) => {
    t.groupBuys.proposeProduct.mockRejectedValue(err);
    await t.fillIn();
    await t.send();
    return t.el.querySelector('ui-alert')?.textContent?.trim();
  };

  it('shows the server’s sentence for an argument it refuses', async () => {
    const t = await setup();
    const err = new ConnectError('invalid argument: 來源連結的網址不能讀', Code.InvalidArgument);
    expect(await refusal(t, err)).toBe('來源連結的網址不能讀');
  });

  it('says there is no such group buy when a new one meets NotFound', async () => {
    const t = await setup();
    expect(await refusal(t, new ConnectError('x', Code.NotFound))).toBe('找不到這個團購');
  });
});

describe('ProposalFormPageComponent, editing', () => {
  it('fills the form and saves the change, with the switch off too', async () => {
    const t = await setup({ proposalId: 'p1', proposals: [proposal()], open: false });
    expect(t.input('url').value).toBe('https://shop.example.com/1');
    expect(t.input('name').value).toBe('限定玩偶');
    expect(t.input('quantity').value).toBe('3');
    expect(t.el.querySelector('ui-contact-fields')).toBeNull();
    await t.type('quantity', '1');
    await t.send();
    expect(t.groupBuys.updateMyProposal).toHaveBeenCalledWith(
      'p1',
      expect.objectContaining({ quantity: 1, name: '限定玩偶', priceOriginal: '12800' }),
    );
    expect(t.groupBuys.proposeProduct).not.toHaveBeenCalled();
  });

  it.each([
    ['closed', { status: LifecycleStatus.CLOSED }, {}, '團購目前沒有開放，不能修改提出'],
    ['decided', {}, { status: ProposalStatus.ACCEPTED }, '這一筆已經處理過了，不能修改'],
  ])('has no form for a %s one', async (_, o, fields, text) => {
    const t = await setup({ ...o, proposalId: 'p1', proposals: [proposal(fields)] });
    expect(t.el.querySelector('form')).toBeNull();
    expect(t.el.textContent).toContain(text);
  });

  it('says so for one that is gone', async () => {
    const t = await setup({ proposalId: 'p9', proposals: [proposal()] });
    expect(t.el.textContent).toContain('找不到這一筆，可能已經撤回');
  });

  it('shows why a stale edit was refused', async () => {
    const t = await setup({ proposalId: 'p1', proposals: [proposal()] });
    t.groupBuys.updateMyProposal.mockRejectedValue(
      new ConnectError(
        'failed precondition: 這一筆已經處理過了，不能修改',
        Code.FailedPrecondition,
      ),
    );
    await t.send();
    expect(t.el.querySelector('ui-alert')?.textContent?.trim()).toBe(
      '這一筆已經處理過了，不能修改',
    );
  });

  it('says the proposal is gone when an edit meets NotFound', async () => {
    const t = await setup({ proposalId: 'p1', proposals: [proposal()] });
    t.groupBuys.updateMyProposal.mockRejectedValue(new ConnectError('x', Code.NotFound));
    await t.send();
    expect(t.el.querySelector('ui-alert')?.textContent?.trim()).toBe('這一筆已經不在了');
  });
});

describe('what a proposal would cost', () => {
  const line = (t: Awaited<ReturnType<typeof setup>>) =>
    t.el.querySelector('[data-testid="estimate"]')?.textContent?.trim();

  it('says how accepting works, whatever is typed', async () => {
    const t = await setup();
    expect(t.el.querySelector('[data-testid="accept-note"]')?.textContent?.trim()).toBe(
      '主辦人接受後會直接加進你的訂單，價格與數量以主辦人接受時為準。',
    );
  });

  it('estimates NT$ and the fee once the price can be read', async () => {
    const t = await setup();
    expect(line(t)).toBeUndefined();
    await t.type('price', '12800');
    expect(line(t)).toBe('約 NT$704 × 1＋代購費 NT$21，共約 NT$725（估計）');
    await t.type('quantity', '2');
    expect(line(t)).toBe('約 NT$704 × 2＋代購費 NT$21 × 2，共約 NT$1,450（估計）');
    await t.type('quantity', '0');
    expect(line(t)).toBeUndefined();
  });

  it('uses the VIP rate for a VIP', async () => {
    const t = await setup({ vip: true });
    await t.type('price', '12800');
    expect(line(t)).toBe('約 NT$640 × 1＋代購費 NT$19，共約 NT$659（估計）');
  });

  it('writes no estimate under whole-order pricing', async () => {
    const t = await setup({ pricingMode: PricingMode.WHOLE_ORDER });
    await t.type('price', '12800');
    expect(line(t)).toBeUndefined();
  });
});
