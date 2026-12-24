import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { create, type MessageInitShape } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { of } from 'rxjs';
import { describe, expect, it, vi } from 'vitest';

import { LifecycleStatus } from '../../core/api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  ProposalSchema,
  ProposalStatus,
  type Proposal,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { ProposalsPageComponent } from './proposals-page.component';

function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

const proposal = (id: string, o: MessageInitShape<typeof ProposalSchema> = {}): Proposal =>
  create(ProposalSchema, {
    id,
    name: `玩偶 ${id}`,
    url: 'https://shop.example.com/1',
    priceOriginal: '12800',
    sourceCurrency: 'JPY',
    quantity: 3,
    status: ProposalStatus.PENDING,
    ...(o as object),
  });

async function setup(
  o: {
    status?: LifecycleStatus;
    open?: boolean;
    proposals?: Proposal[];
    total?: number;
    /** The first read of the list fails. */
    unreadable?: boolean;
  } = {},
) {
  const status = o.status ?? LifecycleStatus.OPEN;
  const proposals = o.proposals ?? [proposal('p1')];
  const groupBuys = {
    getGroupBuy: vi.fn().mockResolvedValue({
      groupBuy: create(GroupBuySchema, {
        id: 'g1',
        status,
        effectiveStatus: status,
        settings: { title: '東京代購', proxy: { proposalsOpen: o.open ?? true } },
      }),
      products: [],
    }),
    getMyGroupBuyOrder: vi.fn().mockResolvedValue(undefined),
    listMyProposals: vi.fn().mockResolvedValue({ proposals, total: o.total ?? proposals.length }),
    withdrawMyProposal: vi.fn().mockResolvedValue(undefined),
  };
  if (o.unreadable) {
    groupBuys.listMyProposals.mockRejectedValueOnce(new ConnectError('x', Code.Unavailable));
  }
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: GroupBuyService, useValue: groupBuys },
      {
        provide: AuthService,
        useValue: {
          whenReady: () => Promise.resolve(),
          isAuthenticated: () => true,
          user: () => ({ id: 'u1' }),
        },
      },
      { provide: ActivatedRoute, useValue: { paramMap: of(convertToParamMap({ id: 'g1' })) } },
    ],
  });
  const fixture = TestBed.createComponent(ProposalsPageComponent);
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
  };
  const el = fixture.nativeElement as HTMLElement;
  const buttons = () =>
    [...el.querySelectorAll<HTMLElement>('ui-sheet button, ui-sheet a[uiButton]')].map((b) =>
      b.textContent?.trim(),
    );
  const byLabel = (label: string) => el.querySelector<HTMLElement>(`[aria-label="${label}"]`);
  const dialogButton = (text: string) =>
    [...document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button')].find(
      (b) => b.textContent?.trim() === text,
    );
  return { fixture, el, settle, groupBuys, buttons, byLabel, dialogButton };
}

async function shown(o: Parameters<typeof setup>[0] = {}) {
  const t = await setup(o);
  await t.settle();
  return t;
}

describe('ProposalsPageComponent', () => {
  it('shows the skeleton while loading', async () => {
    const t = await setup();
    t.fixture.detectChanges();
    expect(t.el.querySelector('ui-skeleton')).not.toBeNull();
  });

  it('lists each with its price, source link, note and status', async () => {
    const t = await shown({
      proposals: [
        proposal('p1', { specName: '紅', note: '要盒子' }),
        proposal('p2', { status: ProposalStatus.REJECTED, rejectReason: '缺貨' }),
        proposal('p3', { status: ProposalStatus.ACCEPTED, converted: true }),
        proposal('p4', { status: ProposalStatus.ACCEPTED, cancelled: true }),
      ],
    });
    const sheet = (id: string) => must(t.el.querySelector(`[data-proposal="${id}"]`));
    expect([...t.el.querySelectorAll('ui-tag')].map((x) => x.textContent?.trim())).toEqual([
      '待審核',
      '已拒絕',
      '已接受',
      '已取消',
    ]);
    expect(sheet('p1').textContent).toContain('¥12,800 × 3');
    expect(sheet('p1').textContent).toContain('紅');
    expect(sheet('p1').textContent).toContain('備註：要盒子');
    const link = must(sheet('p1').querySelector('a.source'));
    expect(link.getAttribute('target')).toBe('_blank');
    expect(link.getAttribute('rel')).toBe('noopener noreferrer');
    expect(link.textContent).toContain('shop.example.com');
    expect(sheet('p2').textContent).toContain('原因：缺貨');
    expect(sheet('p3').textContent).toContain('主辦人已把它轉成上架商品');
  });

  it('offers edit and withdraw on a pending one while open, and 提出商品', async () => {
    const t = await shown();
    expect(t.buttons()).toEqual(['修改', '撤回']);
    expect(t.byLabel('修改 玩偶 p1')?.getAttribute('href')).toBe('/g/g1/proposals/p1/edit');
    expect(t.el.querySelector('a.propose')?.getAttribute('href')).toBe('/g/g1/proposals/new');
    expect(t.el.textContent).not.toContain('團購已截止');
  });

  it('offers no 提出商品 with the switch off, but keeps edit and withdraw', async () => {
    const t = await shown({ open: false });
    expect(t.el.querySelector('a.propose')).toBeNull();
    expect(t.buttons()).toEqual(['修改', '撤回']);
  });

  it('offers only withdraw once closed, and says why', async () => {
    const t = await shown({ status: LifecycleStatus.CLOSED });
    expect(t.buttons()).toEqual(['撤回']);
    expect(t.el.textContent).toContain(
      '團購已截止，不能再修改，但主辦人仍可能接受。不想要了可以撤回。',
    );
    expect(t.el.querySelector('a.propose')).toBeNull();
  });

  it('offers nothing on an archived one, or on a decided one', async () => {
    const archived = await shown({ status: LifecycleStatus.ARCHIVED });
    expect(archived.buttons()).toEqual([]);
    TestBed.resetTestingModule();
    const decided = await shown({
      proposals: [
        proposal('p1', { status: ProposalStatus.ACCEPTED }),
        proposal('p2', { status: ProposalStatus.REJECTED }),
      ],
    });
    expect(decided.buttons()).toEqual([]);
  });

  it('asks before withdrawing, then takes the row away', async () => {
    const t = await shown({ proposals: [proposal('p1'), proposal('p2')] });
    must(t.byLabel('撤回 玩偶 p1')).click();
    await t.settle();
    expect(document.body.textContent).toContain('撤回之後這一筆會刪除。');
    expect(document.body.textContent).not.toContain('撤回後不能再提出');
    expect(t.groupBuys.withdrawMyProposal).not.toHaveBeenCalled();
    must(t.dialogButton('撤回')).click();
    await t.settle();
    expect(t.groupBuys.withdrawMyProposal).toHaveBeenCalledWith('p1');
    await new Promise((r) => setTimeout(r, 400));
    await t.settle();
    expect(t.el.querySelector('[data-proposal="p1"]')).toBeNull();
    expect(t.el.querySelector('[data-proposal="p2"]')).not.toBeNull();
    expect(t.el.textContent).toContain('顯示 1 筆，共 1 筆。');
  });

  it('adds to the question once closed that it cannot be proposed again', async () => {
    const t = await shown({ status: LifecycleStatus.CLOSED });
    must(t.byLabel('撤回 玩偶 p1')).click();
    await t.settle();
    expect(document.body.textContent).toContain('團購已截止，撤回後不能再提出。');
    must(t.dialogButton('取消')).click();
    await t.settle();
    expect(t.groupBuys.withdrawMyProposal).not.toHaveBeenCalled();
  });

  it("keeps the dialog with the server's reason when it was reviewed meanwhile", async () => {
    const t = await shown();
    t.groupBuys.withdrawMyProposal.mockRejectedValue(
      new ConnectError(
        'failed precondition: 這一筆已經處理過了，不能撤回',
        Code.FailedPrecondition,
      ),
    );
    must(t.byLabel('撤回 玩偶 p1')).click();
    await t.settle();
    must(t.dialogButton('撤回')).click();
    await t.settle();
    expect(document.querySelector('.ui-dialog__error')?.textContent?.trim()).toBe(
      '這一筆已經處理過了，不能撤回',
    );
    t.groupBuys.listMyProposals.mockResolvedValue({
      proposals: [proposal('p1', { status: ProposalStatus.ACCEPTED })],
      total: 1,
    });
    must(t.dialogButton('取消')).click();
    await new Promise((r) => setTimeout(r, 400));
    await t.settle();
    expect(t.el.querySelector('ui-tag')?.textContent?.trim()).toBe('已接受');
  });

  it('says it is gone when withdrawing meets NotFound', async () => {
    const t = await shown();
    t.groupBuys.withdrawMyProposal.mockRejectedValue(new ConnectError('x', Code.NotFound));
    must(t.byLabel('撤回 玩偶 p1')).click();
    await t.settle();
    must(t.dialogButton('撤回')).click();
    await t.settle();
    expect(document.querySelector('.ui-dialog__error')?.textContent?.trim()).toBe(
      '這一筆已經不在了',
    );
  });

  it('pages through the proposals, each shown once', async () => {
    const t = await shown({ proposals: [proposal('p1')], total: 3 });
    expect(t.el.textContent).toContain('顯示 1 筆，共 3 筆。');
    t.groupBuys.listMyProposals.mockResolvedValue({
      proposals: [proposal('p1'), proposal('p2'), proposal('p3')],
      total: 3,
    });
    const more = [...t.el.querySelectorAll('button')].find((b) =>
      b.textContent?.includes('載入更多'),
    );
    must(more).click();
    await t.settle();
    expect(t.groupBuys.listMyProposals).toHaveBeenLastCalledWith('g1', 1);
    expect(t.el.querySelectorAll('[data-proposal]')).toHaveLength(3);
    expect(t.el.textContent).not.toContain('載入更多');
  });

  it('keeps the list and says why when the next page fails', async () => {
    const t = await shown({ total: 2 });
    t.groupBuys.listMyProposals.mockRejectedValue(new ConnectError('x', Code.Unavailable));
    must(
      [...t.el.querySelectorAll('button')].find((b) => b.textContent?.includes('載入更多')),
    ).click();
    await t.settle();
    expect(t.el.querySelector('ui-more [role="alert"]')?.textContent).toBe(
      '連不上伺服器，請再試一次',
    );
    expect(t.el.querySelectorAll('[data-proposal]')).toHaveLength(1);
  });

  it('says there is none, with the button only while one can propose', async () => {
    const t = await shown({ proposals: [] });
    expect(t.el.textContent).toContain('你還沒提出商品');
    expect(t.el.querySelector('ui-empty a')?.getAttribute('href')).toBe('/g/g1/proposals/new');
    TestBed.resetTestingModule();
    const closed = await shown({ proposals: [], status: LifecycleStatus.CLOSED });
    expect(closed.el.querySelector('ui-empty a')).toBeNull();
  });

  it('says when the list cannot be read, and reads it again', async () => {
    const t = await shown({ unreadable: true });
    expect(t.el.querySelector('ui-load-error')).not.toBeNull();
    must(t.el.querySelector<HTMLButtonElement>('ui-load-error button')).click();
    await t.settle();
    expect(t.el.querySelector('[data-proposal="p1"]')).not.toBeNull();
  });
});
