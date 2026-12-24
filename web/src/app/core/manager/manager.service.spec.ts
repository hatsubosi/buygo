import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { Code, ConnectError, createRouterTransport } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import {
  GroupBuySchema,
  GroupBuyService as GroupBuyServiceDef,
  type ConfirmPaymentRequest,
  type GetGroupBuyRequest,
  type GetSpecSummaryRequest,
  type RepriceOrdersRequest,
} from '../api/gen/buygo/v1/groupbuy_pb';
import { TransportToken } from '../providers/transport.token';
import { ManagerService } from './manager.service';

function groupBuy(id: string, canManage = true) {
  return create(GroupBuySchema, { id, canManage });
}

function setup(handlers: {
  getGroupBuy?: (req: GetGroupBuyRequest) => unknown;
  getSpecSummary?: (req: GetSpecSummaryRequest) => unknown;
  repriceOrders?: (req: RepriceOrdersRequest) => unknown;
  confirmPayment?: (req: ConfirmPaymentRequest) => unknown;
}) {
  const spies = {
    getGroupBuy: vi.fn(handlers.getGroupBuy ?? ((req) => ({ groupBuy: groupBuy(req.id) }))),
    getSpecSummary: vi.fn(handlers.getSpecSummary ?? (() => ({ pendingPaymentCount: 0 }))),
    repriceOrders: vi.fn(handlers.repriceOrders ?? (() => ({}))),
    confirmPayment: vi.fn(handlers.confirmPayment ?? (() => ({}))),
  };
  const transport = createRouterTransport((router) => {
    router.service(GroupBuyServiceDef, spies as never);
  });
  TestBed.configureTestingModule({
    providers: [{ provide: TransportToken, useValue: transport }],
  });
  return { service: TestBed.inject(ManagerService), ...spies };
}

describe('ManagerService frame', () => {
  it('reads the group buy and its pending payment count', async () => {
    const { service, getSpecSummary } = setup({
      getSpecSummary: () => ({ pendingPaymentCount: 3 }),
    });
    await service.openGroupBuy('g1');
    expect(service.groupBuy()?.id).toBe('g1');
    expect(service.pendingPaymentCount()).toBe(3);
    expect(getSpecSummary.mock.calls[0][0].groupBuyId).toBe('g1');
  });

  it('shows no group buy the caller cannot manage, and no count for it', async () => {
    const { service } = setup({
      getGroupBuy: (req) => ({ groupBuy: groupBuy(req.id, false) }),
      getSpecSummary: () => ({ pendingPaymentCount: 3 }),
    });
    await service.openGroupBuy('g1');
    expect(service.groupBuy()).toBeNull();
    expect(service.frameFailure()).toBe('missing');
    expect(service.pendingPaymentCount()).toBeNull();
  });

  it('keeps the group buy when only the count cannot be read', async () => {
    const { service } = setup({
      getSpecSummary: () => {
        throw new ConnectError('down', Code.Unavailable);
      },
    });
    await service.openGroupBuy('g1');
    expect(service.groupBuy()?.id).toBe('g1');
    expect(service.pendingPaymentCount()).toBeNull();
  });

  it('reads again after a failure only, and says when the group buy is missing', async () => {
    let answer: unknown = new ConnectError('internal error', Code.Internal);
    const { service, getGroupBuy } = setup({
      getGroupBuy: (req) => {
        if (answer) throw answer;
        return { groupBuy: groupBuy(req.id) };
      },
    });
    await service.openGroupBuy('g1');
    expect(service.frameFailure()).toBe('failed');
    answer = undefined;
    service.reopenFrame('g1');
    await vi.waitFor(() => expect(service.groupBuy()?.id).toBe('g1'));
    expect(service.frameFailure()).toBe('');
    service.reopenFrame('g1');
    expect(getGroupBuy).toHaveBeenCalledTimes(2);

    answer = new ConnectError('not found', Code.NotFound);
    await service.openGroupBuy('g2');
    expect(service.frameFailure()).toBe('missing');
    service.reopenFrame('g2');
    expect(getGroupBuy).toHaveBeenCalledTimes(3);
  });

  it('drops the answer of a read that a newer one replaced', async () => {
    let release!: () => void;
    const slow = new Promise<void>((r) => (release = r));
    const { service } = setup({
      getGroupBuy: async (req) => {
        if (req.id === 'old') await slow;
        return { groupBuy: groupBuy(req.id) };
      },
    });
    const first = service.openGroupBuy('old');
    await service.openGroupBuy('new');
    release();
    await first;
    expect(service.groupBuy()?.id).toBe('new');
  });

  it('forgets the previous group buy as soon as another is opened', async () => {
    const { service } = setup({});
    await service.openGroupBuy('g1');
    const next = service.openGroupBuy('g2');
    expect(service.groupBuy()).toBeNull();
    await next;
    expect(service.groupBuy()?.id).toBe('g2');
  });

  it('takes a group buy a page read or saved, but not one of another URL', async () => {
    const { service } = setup({});
    await service.openGroupBuy('g1');
    const saved = create(GroupBuySchema, { id: 'g1', canManage: true, isCreator: true });
    service.showGroupBuy(saved);
    expect(service.groupBuy()).toBe(saved);
    service.showGroupBuy(groupBuy('other'));
    expect(service.groupBuy()).toBe(saved);
  });

  it('reads the count again, and closing forgets everything', async () => {
    let count = 2;
    const { service } = setup({ getSpecSummary: () => ({ pendingPaymentCount: count }) });
    await service.openGroupBuy('g1');
    count = 1;
    await service.refreshPendingPayments('g1');
    expect(service.pendingPaymentCount()).toBe(1);
    service.closeGroupBuy();
    expect(service.groupBuy()).toBeNull();
    expect(service.pendingPaymentCount()).toBeNull();
  });
});

describe('ManagerService wrappers', () => {
  it('sends what each call is given', async () => {
    const { service, repriceOrders, confirmPayment } = setup({});
    await service.repriceOrders('g1', true);
    expect(repriceOrders.mock.calls[0][0]).toMatchObject({ groupBuyId: 'g1', dryRun: true });
    await service.confirmPayment('p1', 250n);
    expect(confirmPayment.mock.calls[0][0]).toMatchObject({
      paymentId: 'p1',
      expectedAmount: 250n,
    });
  });
});

describe('ManagerService wrappers, every one', () => {
  it('sends each call to its RPC with the fields it was given', async () => {
    const calls: Record<string, unknown> = {};
    const record = (name: string) => (req: unknown) => {
      calls[name] = req;
      return {};
    };
    const names = [
      'getSpecSummary',
      'previewAdvance',
      'advanceStatus',
      'failSpecItems',
      'listGroupBuyOrders',
      'getOrder',
      'adjustOrder',
      'setOrderPickup',
      'failOrderItem',
      'markOrderDelivered',
      'addOrderAdjustment',
      'updateOrderAdjustment',
      'deleteOrderAdjustment',
      'addTrackingNumber',
      'updateTrackingNumber',
      'deleteTrackingNumber',
      'addOrderPayment',
      'confirmPayment',
      'rejectPayment',
      'listCosts',
      'addCost',
      'updateCost',
      'deleteCost',
      'previewCostShare',
      'confirmCostShare',
      'unconfirmCostShare',
      'repriceOrders',
      'getProfitSummary',
    ];
    const transport = createRouterTransport((router) => {
      router.service(
        GroupBuyServiceDef,
        Object.fromEntries(names.map((n) => [n, record(n)])) as never,
      );
    });
    TestBed.configureTestingModule({
      providers: [{ provide: TransportToken, useValue: transport }],
    });
    const m = TestBed.inject(ManagerService);

    await m.getSpecSummary('g1');
    await m.previewAdvance({ groupBuyId: 'g1', lines: [{ specId: 's1', quantity: 2 }] });
    await m.advanceStatus({ groupBuyId: 'g1', lines: [{ specId: 's1', quantity: 3 }] });
    await m.failSpecItems({ groupBuyId: 'g1', lines: [{ specId: 's2', quantity: 1 }] });
    await m.listGroupBuyOrders({ groupBuyId: 'g1', query: '王' });
    await m.getOrder('o1');
    await m.adjustOrder({ groupBuyId: 'g1', userId: 'u1' });
    await m.setOrderPickup({ orderId: 'o1', pickupExternalUrl: 'https://x.test' });
    await m.failOrderItem('i1', 2);
    await m.markOrderDelivered('o1', ['i1', 'i2']);
    await m.addOrderAdjustment({ orderId: 'o1', label: '折扣', amount: -50n });
    await m.updateOrderAdjustment('a1', '運費', 60n);
    await m.deleteOrderAdjustment('a2');
    await m.addTrackingNumber({
      target: { case: 'orderId', value: 'o1' },
      number: 'TW123',
      note: '黑貓',
    });
    await m.updateTrackingNumber('t1', 'TW456', '');
    await m.deleteTrackingNumber('t2');
    await m.addOrderPayment({ orderId: 'o1', payment: { amount: 100n } });
    await m.confirmPayment('p1', 100n);
    await m.rejectPayment('p2', '金額不符');
    await m.listCosts('g1');
    await m.addCost({ groupBuyId: 'g1', cost: { name: '關稅' } });
    await m.updateCost('c1', { name: '運費', amount: '300' });
    await m.deleteCost('c2');
    await m.previewCostShare('c3');
    await m.confirmCostShare('c4');
    await m.unconfirmCostShare('c5');
    await m.repriceOrders('g2', false);
    await m.getProfitSummary('g3');

    const expected: Record<string, object> = {
      getSpecSummary: { groupBuyId: 'g1' },
      previewAdvance: { groupBuyId: 'g1', lines: [{ specId: 's1', quantity: 2 }] },
      advanceStatus: { groupBuyId: 'g1', lines: [{ specId: 's1', quantity: 3 }] },
      failSpecItems: { groupBuyId: 'g1', lines: [{ specId: 's2', quantity: 1 }] },
      listGroupBuyOrders: { groupBuyId: 'g1', query: '王' },
      getOrder: { orderId: 'o1' },
      adjustOrder: { groupBuyId: 'g1', userId: 'u1' },
      setOrderPickup: { orderId: 'o1', pickupExternalUrl: 'https://x.test' },
      failOrderItem: { orderItemId: 'i1', quantity: 2 },
      markOrderDelivered: { orderId: 'o1', orderItemIds: ['i1', 'i2'] },
      addOrderAdjustment: { orderId: 'o1', label: '折扣', amount: -50n },
      updateOrderAdjustment: { adjustmentId: 'a1', label: '運費', amount: 60n },
      deleteOrderAdjustment: { adjustmentId: 'a2' },
      addTrackingNumber: {
        target: { case: 'orderId', value: 'o1' },
        number: 'TW123',
        note: '黑貓',
      },
      updateTrackingNumber: { trackingNumberId: 't1', number: 'TW456', note: '' },
      deleteTrackingNumber: { trackingNumberId: 't2' },
      addOrderPayment: { orderId: 'o1', payment: { amount: 100n } },
      confirmPayment: { paymentId: 'p1', expectedAmount: 100n },
      rejectPayment: { paymentId: 'p2', reason: '金額不符' },
      listCosts: { groupBuyId: 'g1' },
      addCost: { groupBuyId: 'g1', cost: { name: '關稅' } },
      updateCost: { costId: 'c1', cost: { name: '運費', amount: '300' } },
      deleteCost: { costId: 'c2' },
      previewCostShare: { costId: 'c3' },
      confirmCostShare: { costId: 'c4' },
      unconfirmCostShare: { costId: 'c5' },
      repriceOrders: { groupBuyId: 'g2', dryRun: false },
      getProfitSummary: { groupBuyId: 'g3' },
    };
    expect(Object.keys(calls).sort()).toEqual([...names].sort());
    for (const [name, fields] of Object.entries(expected)) {
      expect(calls[name], name).toMatchObject(fields);
    }
  });
});

describe('ManagerService, the number of proposals waiting', () => {
  it('is there once a group buy is opened', async () => {
    const { service } = setup({ getSpecSummary: () => ({ pendingProposalCount: 2 }) });
    await service.openGroupBuy('g1');
    expect(service.pendingProposalCount()).toBe(2);
  });

  it('keeps its number when the read is of another group buy', async () => {
    const { service } = setup({
      getSpecSummary: (req) => ({ pendingProposalCount: req.groupBuyId === 'g1' ? 2 : 7 }),
    });
    await service.openGroupBuy('g1');
    await service.refreshPendingProposals('g2');
    expect(service.pendingProposalCount()).toBe(2);
  });

  it('drops an answer that arrives after the frame was closed and opened again', async () => {
    let release: () => void = () => undefined;
    let calls = 0;
    const { service } = setup({
      getSpecSummary: () => {
        const n = ++calls;
        if (n !== 2) return { pendingProposalCount: n };
        return new Promise<void>((r) => (release = r)).then(() => ({ pendingProposalCount: 9 }));
      },
    });
    await service.openGroupBuy('g1');
    const late = service.refreshPendingProposals('g1');
    service.closeGroupBuy();
    await service.openGroupBuy('g1');
    release();
    await late;
    expect(service.pendingProposalCount()).toBe(3);
  });
});
