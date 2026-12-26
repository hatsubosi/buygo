import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { create, type MessageInitShape } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import { NEVER } from 'rxjs';
import { ErrorDetailSchema, LifecycleStatus } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  PricingMode,
  ProposalSchema,
  ProposalStatus,
  ProxyFeeKind,
  RoundingMethod,
  type Proposal,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { ManagerService } from '../../../../core/manager/manager.service';
import { ImageUploadService } from '../../../../core/upload/image-upload.service';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { ProposalReviewPageComponent } from './proposal-review-page.component';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { RejectProposalDialog } from './reject-proposal-dialog';

function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

const proposal = (id: string, o: MessageInitShape<typeof ProposalSchema> = {}): Proposal =>
  create(ProposalSchema, {
    id,
    proposer: { id: 'u-wang', displayName: '王小明' },
    name: `玩偶 ${id}`,
    url: 'https://shop.example.com/1',
    priceOriginal: '12800',
    sourceCurrency: 'JPY',
    quantity: 3,
    version: 4,
    status: ProposalStatus.PENDING,
    ...(o as object),
  });

interface Options {
  status?: LifecycleStatus;
  mode?: PricingMode;
  pending?: Proposal[];
  decided?: Proposal[];
  pendingTotal?: number;
  /** The server's page; everything at once without it. */
  pageSize?: number;
  /** The proposer is a VIP at this rate. */
  vipRate?: string;
  canManage?: boolean;
  /** GetGroupBuy rejects with it. */
  readError?: Error;
}

async function setup(o: Options = {}) {
  const status = o.status ?? LifecycleStatus.OPEN;
  const pending = o.pending ?? [proposal('p1')];
  const decided = o.decided ?? [];
  const groupBuys = {
    getGroupBuy: vi.fn().mockResolvedValue({
      groupBuy: create(GroupBuySchema, {
        id: 'g1',
        canManage: o.canManage ?? true,
        vipExchangeRate: o.vipRate ?? '',
        effectiveStatus: status,
        settings: {
          title: '東京代購',
          sourceCurrency: 'JPY',
          exchangeRate: '0.215',
          pricingMode: o.mode ?? PricingMode.PER_ITEM,
          rounding: { method: RoundingMethod.CEIL, digit: 0 },
          proxy: { proposalsOpen: true, feeKind: ProxyFeeKind.PERCENT, feePercent: '3' },
        },
      }),
      products: [],
    }),
    listVips: vi.fn().mockResolvedValue(o.vipRate ? [{ id: 'u-wang' }] : []),
    listProposals: vi.fn(async (_id: string, which: ProposalStatus, offset = 0) => {
      const pendingCount = o.pendingTotal ?? pending.length;
      const size = o.pageSize ?? 50;
      return which === ProposalStatus.PENDING
        ? { proposals: pending.slice(offset, offset + size), total: pendingCount, pendingCount }
        : {
            proposals: [...pending, ...decided].slice(offset, offset + size),
            total: pendingCount + decided.length,
            pendingCount,
          };
    }),
    acceptProposal: vi.fn().mockResolvedValue(undefined),
    rejectProposal: vi.fn().mockResolvedValue(undefined),
  };
  const manager = {
    showGroupBuy: vi.fn(),
    reopenFrame: vi.fn(),
    refreshPendingProposals: vi.fn().mockResolvedValue(undefined),
  };
  if (o.readError) groupBuys.getGroupBuy.mockRejectedValue(o.readError);
  const toast = { show: vi.fn(), error: vi.fn() };
  const uploads = { upload: vi.fn().mockResolvedValue({ key: 'img-1', publicUrl: '/i/1' }) };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: GroupBuyService, useValue: groupBuys },
      { provide: ManagerService, useValue: manager },
      { provide: ImageUploadService, useValue: uploads },
      { provide: UiToastService, useValue: toast },
      {
        provide: ActivatedRoute,
        useValue: {
          snapshot: { pathFromRoot: [{ paramMap: convertToParamMap({ id: 'g1' }) }] },
        },
      },
    ],
  });
  const fixture = TestBed.createComponent(ProposalReviewPageComponent);
  const settle = async (ms = 0) => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r, ms));
    fixture.detectChanges();
  };
  await settle();
  const el = fixture.nativeElement as HTMLElement;
  const button = (text: string, inside: ParentNode = document) =>
    [...inside.querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.textContent?.trim() === text || b.getAttribute('aria-label') === text,
    );
  const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]');
  const field = (name: string) =>
    must(document.querySelector<HTMLInputElement>(`[role="dialog"] [formcontrolname=${name}]`));
  const type = async (name: string, value: string) => {
    field(name).value = value;
    field(name).dispatchEvent(new Event('input'));
    await settle();
  };
  const open = async (label: string) => {
    must(button(label, el)).click();
    await settle();
  };
  const submit = async (text: string) => {
    must(button(text, must(dialog()))).click();
    await settle(400);
  };
  const preview = () =>
    document.querySelector('[data-testid="accept-preview"]')?.textContent?.trim();
  return {
    el,
    groupBuys,
    manager,
    toast,
    settle,
    button,
    dialog,
    field,
    type,
    open,
    submit,
    preview,
  };
}

const conflict = () =>
  new ConnectError('aborted: 提出的內容剛被改過，請重新整理', Code.Aborted, undefined, [
    { desc: ErrorDetailSchema, value: { reason: 'CONFLICT' } },
  ]);

afterEach(() => {
  document.querySelectorAll('.cdk-overlay-container').forEach((c) => (c.innerHTML = ''));
});

describe('ProposalReviewPageComponent', () => {
  it('shows each waiting one with who proposed it and what it comes to', async () => {
    const t = await setup({ pending: [proposal('p1', { note: '要盒子', specName: '紅' })] });
    const card = must(t.el.querySelector('[data-proposal="p1"]'));
    for (const words of [
      '王小明',
      '待審核',
      '規格：紅',
      '¥12,800 × 3',
      // 12800 × 0.215 = 2752.
      '單價 NT$2,752',
      'shop.example.com',
      '備註：要盒子',
    ]) {
      expect(card.textContent).toContain(words);
    }
    expect(card.querySelector('a.source')?.getAttribute('rel')).toBe('noopener noreferrer');
  });

  it('reads the decided ones after the waiting ones', async () => {
    const t = await setup({
      decided: [
        proposal('d1', { status: ProposalStatus.REJECTED, rejectReason: '缺貨' }),
        proposal('d2', { status: ProposalStatus.ACCEPTED, converted: true }),
      ],
    });
    must(t.button('已處理', t.el)).click();
    await t.settle();
    expect(t.groupBuys.listProposals).toHaveBeenLastCalledWith('g1', ProposalStatus.UNSPECIFIED, 1);
    expect([...t.el.querySelectorAll('ui-tag')].map((x) => x.textContent?.trim())).toEqual([
      '已拒絕',
      '已接受',
    ]);
    expect(t.el.textContent).toContain('原因：缺貨');
    expect(t.el.textContent).toContain('已轉成上架商品');
    expect(t.button('接受 玩偶 d1', t.el)).toBeUndefined();
  });

  it('gives a decided one only what was typed, marked as such: no NT$ price', async () => {
    // Accepted at another price than typed; a proposal does not carry it.
    const t = await setup({ decided: [proposal('d1', { status: ProposalStatus.ACCEPTED })] });
    expect(t.el.textContent).not.toContain('提出時');
    must(t.button('已處理', t.el)).click();
    await t.settle();
    const card = must(t.el.querySelector('[data-proposal="d1"]'));
    expect(card.textContent).toContain('提出時：¥12,800 × 3');
    expect(card.textContent).not.toContain('NT$');
  });

  it('pages the waiting ones', async () => {
    const t = await setup({ pending: [proposal('p1'), proposal('p2')], pendingTotal: 2 });
    expect(t.el.textContent).toContain('顯示 2 筆，共 2 筆。');
    expect(t.el.textContent).not.toContain('載入更多');
  });

  it('says when there is none', async () => {
    const t = await setup({ pending: [] });
    expect(t.el.textContent).toContain('沒有待審核的提出');
    must(t.button('已處理', t.el)).click();
    await t.settle();
    expect(t.el.textContent).toContain('還沒有處理過的提出');
  });

  it('has no 接受 or 拒絕 once archived', async () => {
    const t = await setup({ status: LifecycleStatus.ARCHIVED });
    expect(t.button('接受 玩偶 p1', t.el)).toBeUndefined();
    expect(t.button('拒絕 玩偶 p1', t.el)).toBeUndefined();
  });

  it('starts the accept dialog from what the member typed and shows what it comes to', async () => {
    const t = await setup();
    await t.open('接受 玩偶 p1');
    expect([t.field('name').value, t.field('price').value, t.field('quantity').value]).toEqual([
      '玩偶 p1',
      '12800',
      '3',
    ]);
    expect(t.preview()).toBe('（單價 NT$2,752＋代購費 NT$83）× 3，共 NT$8,505');
    expect(t.dialog()?.textContent).not.toContain('和成員填的不同');
    await t.type('price', '12650');
    await t.type('quantity', '2');
    expect(t.preview()).toBe('（單價 NT$2,720＋代購費 NT$82）× 2，共 NT$5,604');
    expect(t.dialog()?.textContent).toContain('和成員填的不同；接受後直接成立，不用他同意。');
    const typed = t.dialog()?.querySelector('[data-testid="typed"]');
    expect(typed?.textContent?.trim()).toBe('成員填的：¥12,800 × 3');
    expect(typed?.nextElementSibling?.classList).toContain('differs');
    await t.submit('接受');
    expect(t.groupBuys.acceptProposal).toHaveBeenCalledWith({
      proposalId: 'p1',
      expectedVersion: 4,
      name: '玩偶 p1',
      priceOriginal: '12650',
      quantity: 2,
      imageKey: '',
    });
    expect(t.toast.show).toHaveBeenCalledWith('已接受');
    expect(t.manager.refreshPendingProposals).toHaveBeenCalledWith('g1');
  });

  it('shows the foreign subtotal under whole-order pricing', async () => {
    const t = await setup({ mode: PricingMode.WHOLE_ORDER });
    await t.open('接受 玩偶 p1');
    expect(t.preview()).toBe('外幣小計 ¥38,400');
  });

  it('sends nothing while a field is wrong', async () => {
    const t = await setup();
    await t.open('接受 玩偶 p1');
    await t.type('quantity', '0');
    await t.submit('接受');
    expect(t.groupBuys.acceptProposal).not.toHaveBeenCalled();
    expect(t.dialog()?.textContent).toContain('請填 1 到 100,000 的整數');
  });

  it.each(['接受', '拒絕'])(
    'closes, says so and reads again when %s meets a newer version',
    async (verb) => {
      const t = await setup();
      t.groupBuys.acceptProposal.mockRejectedValue(conflict());
      t.groupBuys.rejectProposal.mockRejectedValue(conflict());
      await t.open(`${verb} 玩偶 p1`);
      const reads = t.groupBuys.listProposals.mock.calls.length;
      await t.submit(verb);
      expect(t.dialog()).toBeNull();
      expect(t.el.querySelector('ui-alert')?.textContent?.trim()).toBe(
        '成員剛改過這一筆，請看過新的內容再決定',
      );
      expect(t.groupBuys.listProposals.mock.calls.length).toBe(reads + 1);
      expect(t.toast.show).not.toHaveBeenCalled();
    },
  );

  it('keeps the dialog with the reason for any other refusal', async () => {
    const t = await setup();
    t.groupBuys.acceptProposal.mockRejectedValue(
      new ConnectError(
        'failed precondition: 提出的人已被停權，不能替他建立訂單',
        Code.FailedPrecondition,
      ),
    );
    await t.open('接受 玩偶 p1');
    await t.submit('接受');
    expect(t.dialog()?.querySelector('.ui-dialog__error')?.textContent?.trim()).toBe(
      '提出的人已被停權，不能替他建立訂單',
    );
  });

  it('opens the reason for a rejection as a sheet on phones', async () => {
    const t = await setup();
    const open = vi
      .spyOn(TestBed.inject(UiDialog), 'open')
      .mockReturnValue({ closed: NEVER } as never);
    await t.open('拒絕 玩偶 p1');
    expect(open).toHaveBeenCalledExactlyOnceWith(
      RejectProposalDialog,
      expect.objectContaining({ sheetOnPhone: true }),
    );
  });

  it('rejects with the reason, which the proposer sees', async () => {
    const t = await setup();
    await t.open('拒絕 玩偶 p1');
    expect(t.dialog()?.textContent).toContain('會顯示給提出的人');
    const reason = must(t.dialog()?.querySelector('textarea'));
    reason.value = '字'.repeat(201);
    reason.dispatchEvent(new Event('input'));
    await t.submit('拒絕');
    expect(t.dialog()?.textContent).toContain('原因最多 200 個字');
    expect(t.groupBuys.rejectProposal).not.toHaveBeenCalled();
    reason.value = ' 缺貨 ';
    reason.dispatchEvent(new Event('input'));
    await t.submit('拒絕');
    expect(t.groupBuys.rejectProposal).toHaveBeenCalledWith('p1', 4, '缺貨');
    expect(t.toast.show).toHaveBeenCalledWith('已拒絕');
  });
});

describe('ProposalReviewPageComponent, a list of more than one page', () => {
  const ids = (el: HTMLElement) =>
    [...el.querySelectorAll('[data-proposal]')].map((c) => c.getAttribute('data-proposal'));
  const more = async (t: Awaited<ReturnType<typeof setup>>) => {
    must(t.button('載入更多', t.el)).click();
    await t.settle();
  };
  const done = (id: string) => proposal(id, { status: ProposalStatus.ACCEPTED });

  it('loads the waiting ones on from those on screen', async () => {
    const t = await setup({ pending: ['p1', 'p2', 'p3'].map((id) => proposal(id)), pageSize: 1 });
    expect(ids(t.el)).toEqual(['p1']);
    await more(t);
    await more(t);
    expect(t.groupBuys.listProposals).toHaveBeenLastCalledWith('g1', ProposalStatus.PENDING, 2);
    expect(ids(t.el)).toEqual(['p1', 'p2', 'p3']);
    expect(t.button('載入更多', t.el)).toBeUndefined();
  });

  it('counts and loads the decided ones without the waiting ones', async () => {
    const t = await setup({ decided: ['d1', 'd2', 'd3'].map(done), pageSize: 2 });
    must(t.button('已處理', t.el)).click();
    await t.settle();
    expect(t.el.textContent).toContain('顯示 2 筆，共 3 筆。');
    await more(t);
    expect(t.groupBuys.listProposals).toHaveBeenLastCalledWith('g1', ProposalStatus.UNSPECIFIED, 3);
    expect(ids(t.el)).toEqual(['d1', 'd2', 'd3']);
    expect(t.button('載入更多', t.el)).toBeUndefined();
  });

  it('keeps one proposed between two pages out of the decided ones', async () => {
    const pending = [proposal('p1')];
    const t = await setup({ pending, decided: ['d1', 'd2'].map(done), pageSize: 1 });
    must(t.button('已處理', t.el)).click();
    await t.settle();
    pending.push(proposal('p2'), proposal('p3'));
    await more(t);
    expect(ids(t.el)).toEqual(['d1']);
  });

  it('reads the decided ones again when one was proposed meanwhile', async () => {
    const pending = [proposal('p1')];
    const t = await setup({ pending, decided: [done('d1')], pageSize: 1 });
    pending.push(proposal('p2'));
    must(t.button('已處理', t.el)).click();
    await t.settle();
    expect(t.groupBuys.listProposals).toHaveBeenLastCalledWith('g1', ProposalStatus.UNSPECIFIED, 2);
    expect(ids(t.el)).toEqual(['d1']);
  });
});

describe('ProposalReviewPageComponent, who and when', () => {
  it('prices a VIP proposer at the VIP rate, on the row and in the dialog', async () => {
    const t = await setup({ vipRate: '0.2' });
    expect(t.groupBuys.listVips).toHaveBeenCalledWith('g1');
    // 12,800 × 0.2 = 2,560; 3% up is 77.
    expect(t.el.querySelector('[data-proposal="p1"]')?.textContent).toContain('單價 NT$2,560');
    await t.open('接受 玩偶 p1');
    expect(t.preview()).toBe('（單價 NT$2,560＋代購費 NT$77）× 3，共 NT$7,911');
  });

  it('still reviews after the group buy closed', async () => {
    const t = await setup({ status: LifecycleStatus.CLOSED });
    expect(t.button('接受 玩偶 p1', t.el)).toBeDefined();
    expect(t.button('拒絕 玩偶 p1', t.el)).toBeDefined();
  });

  it('shows nothing to somebody who cannot manage it', async () => {
    const t = await setup({ canManage: false });
    expect(t.el.textContent).toContain('找不到這個團購');
    expect(t.groupBuys.listProposals).not.toHaveBeenCalled();
  });

  it('says the group buy is not there when the server says NotFound', async () => {
    const t = await setup({ readError: new ConnectError('x', Code.NotFound) });
    expect(t.el.textContent).toContain('找不到這個團購');
  });

  it('tags an accepted one whose line is gone as cancelled', async () => {
    const t = await setup({
      decided: [proposal('d1', { status: ProposalStatus.ACCEPTED, cancelled: true })],
    });
    must(t.button('已處理', t.el)).click();
    await t.settle();
    expect(t.el.querySelector('[data-proposal="d1"] ui-tag')?.textContent?.trim()).toBe('已取消');
  });

  it('says a proposal is gone when deciding meets NotFound', async () => {
    const t = await setup();
    t.groupBuys.acceptProposal.mockRejectedValue(new ConnectError('x', Code.NotFound));
    await t.open('接受 玩偶 p1');
    await t.submit('接受');
    expect(t.dialog()?.querySelector('.ui-dialog__error')?.textContent?.trim()).toBe(
      '這一筆已經不在了',
    );
  });

  it('does not repeat the member’s price when only the name differs', async () => {
    const t = await setup();
    await t.open('接受 玩偶 p1');
    await t.type('name', '別的名字');
    expect(t.dialog()?.textContent).toContain('和成員填的不同');
    expect(t.dialog()?.querySelector('[data-testid="typed"]')).toBeNull();
  });

  it('warns when only the quantity differs from what was typed', async () => {
    const t = await setup();
    await t.open('接受 玩偶 p1');
    await t.type('quantity', '2');
    expect(t.dialog()?.textContent).toContain('和成員填的不同');
  });

  it('sends the picture that was added on accepting', async () => {
    const t = await setup();
    await t.open('接受 玩偶 p1');
    const input = must(t.dialog()?.querySelector<HTMLInputElement>('input[type="file"]'));
    Object.defineProperty(input, 'files', { value: [new File(['x'], 'a.png')] });
    input.dispatchEvent(new Event('change'));
    await t.settle();
    await t.submit('接受');
    expect(t.groupBuys.acceptProposal).toHaveBeenCalledWith(
      expect.objectContaining({ imageKey: 'img-1' }),
    );
  });

  it('takes a reason of 200 characters, and not of 201', async () => {
    const t = await setup();
    await t.open('拒絕 玩偶 p1');
    const reason = must(t.dialog()?.querySelector('textarea'));
    reason.value = '字'.repeat(201);
    reason.dispatchEvent(new Event('input'));
    await t.submit('拒絕');
    expect(t.groupBuys.rejectProposal).not.toHaveBeenCalled();
    reason.value = '字'.repeat(200);
    reason.dispatchEvent(new Event('input'));
    await t.submit('拒絕');
    expect(t.groupBuys.rejectProposal).toHaveBeenCalledWith('p1', 4, '字'.repeat(200));
  });
});

describe('ProposalReviewPageComponent, an answer that comes too late', () => {
  type Page = Awaited<ReturnType<typeof setup>>;
  const ids = (el: HTMLElement) =>
    [...el.querySelectorAll('[data-proposal]')].map((c) => c.getAttribute('data-proposal'));
  const answer = (list: string[], total = list.length) => ({
    proposals: list.map((id) => proposal(id)),
    total,
    pendingCount: total,
  });
  /** Holds the next read of the list; call what it returns to answer it. */
  const hold = (t: Page, late: ReturnType<typeof answer>) => {
    let release: () => void = () => undefined;
    t.groupBuys.listProposals.mockImplementationOnce(
      () => new Promise((r) => (release = () => r(late))),
    );
    return async () => {
      release();
      await t.settle();
    };
  };
  const reject = async (t: Page, id: string) => {
    await t.open(`拒絕 玩偶 ${id}`);
    await t.submit('拒絕');
  };

  it('keeps the newer list when an earlier read answers after it', async () => {
    const pending = [proposal('p1'), proposal('p2')];
    const t = await setup({ pending });
    const release = hold(t, answer(['p2']));
    pending.shift();
    await reject(t, 'p1');
    pending.shift();
    await reject(t, 'p2');
    expect(ids(t.el)).toEqual([]);
    await release();
    expect(ids(t.el)).toEqual([]);
  });

  it('drops a page loaded for the list as it was before a decision', async () => {
    const pending = [proposal('p1'), proposal('p2')];
    const t = await setup({ pending, pageSize: 1 });
    const release = hold(t, answer(['p2'], 2));
    must(t.button('載入更多', t.el)).click();
    await t.settle();
    pending.shift();
    await reject(t, 'p1');
    expect(ids(t.el)).toEqual(['p2']);
    await release();
    expect(ids(t.el)).toEqual(['p2']);
  });

  it('reads 已處理 again when its answer is from before a decision', async () => {
    const decided = [proposal('d1', { status: ProposalStatus.ACCEPTED })];
    const t = await setup({ decided });
    // No decided one yet, p1 still waiting: the count matches, so only its age tells.
    const release = hold(t, { proposals: [], total: 1, pendingCount: 1 });
    must(t.button('已處理', t.el)).click();
    await t.settle();
    must(t.button('待審核', t.el)).click();
    await t.settle();
    await reject(t, 'p1');
    await release();
    must(t.button('已處理', t.el)).click();
    await t.settle();
    expect(ids(t.el)).toEqual(['d1']);
  });
});

describe('ProposalReviewPageComponent, a decided row and a whole-order price', () => {
  it('shows when it was decided, not when it was proposed', async () => {
    const at = (day: number) => ({ seconds: BigInt(Date.UTC(2026, 11, day, 4) / 1000) });
    const t = await setup({
      pending: [proposal('p1', { createdAt: at(1) })],
      decided: [
        proposal('d1', { status: ProposalStatus.ACCEPTED, createdAt: at(2), decidedAt: at(20) }),
      ],
    });
    const when = (id: string) =>
      t.el.querySelector(`[data-proposal="${id}"] .who .muted`)?.textContent;
    expect(when('p1')).toContain('2026/12/01');
    must(t.button('已處理', t.el)).click();
    await t.settle();
    expect(when('d1')).toContain('2026/12/20');
  });

  it('calls a whole-order price an estimate', async () => {
    const t = await setup({ mode: PricingMode.WHOLE_ORDER });
    const text = t.el.querySelector('[data-proposal="p1"]')?.textContent;
    expect(text).toContain('約 NT$2,752');
    expect(text).not.toContain('單價');
  });
});
