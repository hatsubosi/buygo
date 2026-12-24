import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { Code, ConnectError, createRouterTransport } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { ContactPlatform, LifecycleStatus, PaymentMethod } from '../api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  GroupBuyService as GroupBuyServiceDef,
  GroupBuySettingsSchema,
  type ListManagerGroupBuysRequest,
  ManagerGroupBuySchema,
  ProductInputSchema,
  ProductSchema,
  SpecTemplateSchema,
  RateRoundingTemplateSchema,
  RoundingMethod,
  type CreateRateRoundingTemplateRequest,
  type CreateSpecTemplateRequest,
  type DeleteRateRoundingTemplateRequest,
  type DeleteSpecTemplateRequest,
  type UpdateRateRoundingTemplateRequest,
  type UpdateSpecTemplateRequest,
  type AddProductRequest,
  type DeleteProductRequest,
  type UpdateGroupBuyStatusRequest,
  type UpdateProductRequest,
  OrderSchema,
  PickupType,
  type AddMyPaymentRequest,
  type CancelOrderRequest,
  type DeleteMyPaymentRequest,
  type GetMyOrdersRequest,
  type SaveMyOrderRequest,
  type UpdateMyPaymentRequest,
  type UpdateMyPickupRequest,
} from '../api/gen/buygo/v1/groupbuy_pb';
import { TransportToken } from '../providers/transport.token';
import { GroupBuyService, MANAGER_PAGE_SIZE, MY_ORDERS_PAGE_SIZE } from './groupbuy.service';

function row(id: string) {
  return create(ManagerGroupBuySchema, {
    groupBuy: create(GroupBuySchema, { id }),
    orderCount: 2,
  });
}

describe('GroupBuyService manager list', () => {
  function setup(respond: (req: ListManagerGroupBuysRequest) => unknown) {
    const listManagerGroupBuys = vi.fn(respond);
    const transport = createRouterTransport((router) => {
      router.service(GroupBuyServiceDef, {
        listManagerGroupBuys: listManagerGroupBuys as never,
      });
    });
    TestBed.configureTestingModule({
      providers: [{ provide: TransportToken, useValue: transport }],
    });
    return { service: TestBed.inject(GroupBuyService), listManagerGroupBuys };
  }

  it('reads the list from the start and keeps the total', async () => {
    const { service, listManagerGroupBuys } = setup(() => ({
      groupBuys: [row('a'), row('b')],
      pageInfo: { total: 5 },
    }));
    await service.loadManagerGroupBuys(true);
    expect(service.managerGroupBuys().map((r) => r.groupBuy?.id)).toEqual(['a', 'b']);
    expect(service.managerTotal()).toBe(5);
    const req = listManagerGroupBuys.mock.calls[0][0];
    expect(req.includeArchived).toBe(true);
    expect(req.page?.offset).toBe(0);
    expect(req.page?.limit).toBe(MANAGER_PAGE_SIZE);
  });

  it('appends the next page after the rows it already has', async () => {
    const { service, listManagerGroupBuys } = setup((req) => ({
      groupBuys: req.page?.offset ? [row('c')] : [row('a'), row('b')],
      pageInfo: { total: 3 },
    }));
    await service.loadManagerGroupBuys(false);
    await service.loadMoreManagerGroupBuys(false);
    expect(service.managerGroupBuys().map((r) => r.groupBuy?.id)).toEqual(['a', 'b', 'c']);
    expect(listManagerGroupBuys.mock.calls[1][0].page?.offset).toBe(2);
  });

  it('keeps the old rows when a reload fails', async () => {
    let fail = false;
    const { service } = setup(() => {
      if (fail) throw new ConnectError('down', Code.Unavailable);
      return { groupBuys: [row('a')], pageInfo: { total: 1 } };
    });
    await service.loadManagerGroupBuys(false);
    fail = true;
    await expect(service.loadManagerGroupBuys(true)).rejects.toThrow();
    expect(service.managerGroupBuys()).toHaveLength(1);
  });

  it('forgets the list on clear', async () => {
    const { service } = setup(() => ({ groupBuys: [row('a')], pageInfo: { total: 1 } }));
    await service.loadManagerGroupBuys(false);
    service.clearManagerGroupBuys();
    expect(service.managerGroupBuys()).toEqual([]);
    expect(service.managerTotal()).toBe(0);
  });
});

describe('GroupBuyService sysadmin list', () => {
  function setup(respond: (req: unknown) => unknown) {
    const listAllGroupBuys = vi.fn(respond);
    const transport = createRouterTransport((router) => {
      router.service(GroupBuyServiceDef, { listAllGroupBuys: listAllGroupBuys as never });
    });
    TestBed.configureTestingModule({
      providers: [{ provide: TransportToken, useValue: transport }],
    });
    return { service: TestBed.inject(GroupBuyService), listAllGroupBuys };
  }

  it('passes the query, limit and offset through and returns the rows and total', async () => {
    const { service, listAllGroupBuys } = setup(() => ({
      groupBuys: [create(GroupBuySchema, { id: 'a' }), create(GroupBuySchema, { id: 'b' })],
      pageInfo: { total: 7 },
    }));
    const page = await service.listAllGroupBuys('春酒', 20, 40);
    expect(page.groupBuys.map((g) => g.id)).toEqual(['a', 'b']);
    expect(page.total).toBe(7);
    expect(listAllGroupBuys.mock.calls[0][0]).toMatchObject({
      query: '春酒',
      page: { limit: 20, offset: 40 },
    });
  });

  it('falls back to the row count when the answer has no page info', async () => {
    const { service } = setup(() => ({ groupBuys: [create(GroupBuySchema, { id: 'a' })] }));
    const page = await service.listAllGroupBuys('', 20, 0);
    expect(page.total).toBe(1);
  });
});

describe('GroupBuyService settings page wrappers', () => {
  function setup(impl: Record<string, (req: never) => unknown>) {
    const spies = Object.fromEntries(Object.entries(impl).map(([k, f]) => [k, vi.fn(f)]));
    const transport = createRouterTransport((router) => {
      router.service(GroupBuyServiceDef, spies as never);
    });
    TestBed.configureTestingModule({
      providers: [{ provide: TransportToken, useValue: transport }],
    });
    return { service: TestBed.inject(GroupBuyService), spies };
  }
  const gb = { groupBuy: create(GroupBuySchema, { id: 'g1' }) };

  it('reopens with a new deadline, with none, or leaves the deadline alone', async () => {
    const { service, spies } = setup({ updateGroupBuyStatus: () => gb });
    const when = new Date('2026-12-31T15:59:00Z');
    await service.updateStatus('g1', LifecycleStatus.OPEN, { newDeadline: when });
    await service.updateStatus('g1', LifecycleStatus.OPEN, { clearDeadline: true });
    await service.updateStatus('g1', LifecycleStatus.CLOSED);
    const reqs = spies['updateGroupBuyStatus'].mock.calls.map(
      (c) => c[0] as unknown as UpdateGroupBuyStatusRequest,
    );
    expect(reqs[0].newDeadline && timestampDate(reqs[0].newDeadline).toISOString()).toBe(
      when.toISOString(),
    );
    expect(reqs[0].clearDeadline).toBe(false);
    expect(reqs[1].newDeadline).toBeUndefined();
    expect(reqs[1].clearDeadline).toBe(true);
    expect([reqs[2].status, reqs[2].newDeadline, reqs[2].clearDeadline]).toEqual([
      LifecycleStatus.CLOSED,
      undefined,
      false,
    ]);
  });

  it('passes the IDs through and returns the answers', async () => {
    const { service, spies } = setup({
      createGroupBuy: () => gb,
      updateGroupBuy: () => gb,
      transferGroupBuy: () => gb,
      deleteGroupBuy: () => ({}),
      createManagerInvite: () => ({ token: 'secret', invite: { id: 'i1' } }),
      revokeManagerInvite: () => ({}),
      removeManager: () => ({}),
      addManagersFromFavorites: () => ({ managers: [{ id: 'u2' }] }),
      listRateRoundingTemplates: () => ({ templates: [{ id: 't1' }] }),
    });
    const settings = create(GroupBuySettingsSchema, { title: 'x' });
    expect((await service.createGroupBuy(settings)).id).toBe('g1');
    expect((await service.updateGroupBuy('g1', settings)).id).toBe('g1');
    expect((await service.transferGroupBuy('g1', 'u9')).id).toBe('g1');
    await service.deleteGroupBuy('g1');
    expect((await service.createManagerInvite('g1')).token).toBe('secret');
    await service.revokeManagerInvite('i1');
    await service.removeManager('g1', 'u2');
    expect((await service.addManagersFromFavorites('g1', ['u2'])).map((u) => u.id)).toEqual(['u2']);
    expect((await service.listRateRoundingTemplates()).map((t) => t.id)).toEqual(['t1']);
    const arg = (name: string) => spies[name].mock.calls[0][0] as Record<string, unknown>;
    expect(arg('updateGroupBuy')).toMatchObject({ id: 'g1' });
    expect(arg('transferGroupBuy')).toMatchObject({ id: 'g1', newCreatorUserId: 'u9' });
    expect(arg('deleteGroupBuy')).toMatchObject({ id: 'g1' });
    expect(arg('createManagerInvite')).toMatchObject({ groupBuyId: 'g1' });
    expect(arg('revokeManagerInvite')).toMatchObject({ inviteId: 'i1' });
    expect(arg('removeManager')).toMatchObject({ groupBuyId: 'g1', userId: 'u2' });
    expect(arg('addManagersFromFavorites')).toMatchObject({ groupBuyId: 'g1', userIds: ['u2'] });
  });

  it('treats an answer without a group buy as an error', async () => {
    const { service } = setup({ updateGroupBuy: () => ({}) });
    await expect(service.updateGroupBuy('g1', create(GroupBuySettingsSchema))).rejects.toThrow();
  });
});

describe('GroupBuyService product wrappers', () => {
  function setup(product: unknown = create(ProductSchema, { id: 'p1', name: '白色戀人' })) {
    const addProduct = vi.fn<(req: AddProductRequest) => unknown>(() => ({ product }));
    const updateProduct = vi.fn<(req: UpdateProductRequest) => unknown>(() => ({ product }));
    const deleteProduct = vi.fn<(req: DeleteProductRequest) => unknown>(() => ({}));
    const transport = createRouterTransport((router) => {
      router.service(GroupBuyServiceDef, {
        addProduct: addProduct as never,
        updateProduct: updateProduct as never,
        deleteProduct: deleteProduct as never,
        listSpecTemplates: (() => ({
          templates: [
            create(SpecTemplateSchema, { id: 't1', name: '尺寸', specNames: ['S', 'M'] }),
          ],
        })) as never,
      });
    });
    TestBed.configureTestingModule({
      providers: [{ provide: TransportToken, useValue: transport }],
    });
    return { service: TestBed.inject(GroupBuyService), addProduct, updateProduct, deleteProduct };
  }

  const input = create(ProductInputSchema, {
    name: '白色戀人',
    priceOriginal: '1490',
    specs: [{ id: 'sp-default', name: '', maxQuantity: 3 }],
  });

  it('adds, updates and deletes with the IDs and input passed through', async () => {
    const { service, addProduct, updateProduct, deleteProduct } = setup();
    expect((await service.addProduct('g1', input)).id).toBe('p1');
    expect(addProduct.mock.calls[0][0].groupBuyId).toBe('g1');
    expect(addProduct.mock.calls[0][0].product?.specs[0].maxQuantity).toBe(3);

    await service.updateProduct('p1', input);
    const upd = updateProduct.mock.calls[0][0];
    expect(upd.productId).toBe('p1');
    expect(upd.product?.specs[0].id).toBe('sp-default');

    await service.deleteProduct('p1');
    expect(deleteProduct.mock.calls[0][0].productId).toBe('p1');
  });

  it('lists the spec templates', async () => {
    const { service } = setup();
    const templates = await service.listSpecTemplates();
    expect(templates.map((t) => t.specNames)).toEqual([['S', 'M']]);
  });

  it('treats an answer without a product as an error', async () => {
    const { service } = setup(null);
    await expect(service.addProduct('g1', input)).rejects.toThrow();
    await expect(service.updateProduct('p1', input)).rejects.toThrow();
  });
});

describe('GroupBuyService member order', () => {
  function setup(impl: Record<string, (req: never) => unknown>) {
    const calls: Record<string, unknown[]> = {};
    const handlers: Record<string, unknown> = {};
    for (const [name, fn] of Object.entries(impl)) {
      calls[name] = [];
      handlers[name] = (req: never) => {
        calls[name].push(req);
        return fn(req);
      };
    }
    const transport = createRouterTransport((router) => {
      router.service(GroupBuyServiceDef, handlers as never);
    });
    TestBed.configureTestingModule({
      providers: [{ provide: TransportToken, useValue: transport }],
    });
    return { service: TestBed.inject(GroupBuyService), calls };
  }

  const order = (id: string) => create(OrderSchema, { id });

  it('reads the order of a group buy, undefined when there is none', async () => {
    let has = true;
    const { service } = setup({
      getMyGroupBuyOrder: () => (has ? { order: order('o1') } : {}),
    });
    expect((await service.getMyGroupBuyOrder('gb'))?.id).toBe('o1');
    has = false;
    expect(await service.getMyGroupBuyOrder('gb')).toBeUndefined();
  });

  it('pages my orders and keeps the total', async () => {
    const { service, calls } = setup({
      getMyOrders: () => ({ orders: [order('a')], pageInfo: { total: 7 } }),
    });
    expect(await service.getMyOrders(200)).toEqual({
      orders: [expect.objectContaining({ id: 'a' })],
      total: 7,
    });
    const req = calls['getMyOrders'][0] as GetMyOrdersRequest;
    expect(req.page?.offset).toBe(200);
    expect(req.page?.limit).toBe(MY_ORDERS_PAGE_SIZE);
  });

  it('saves the whole selection and reports a cancel', async () => {
    let cancel = false;
    const { service, calls } = setup({
      saveMyOrder: () => (cancel ? { cancelled: true } : { order: order('o1') }),
    });
    const saved = await service.saveMyOrder({
      groupBuyId: 'gb',
      items: [{ specId: 's', quantity: 2 }],
      contact: { platform: ContactPlatform.LINE, handle: '@me' },
      pickup: { type: PickupType.SELF },
      noticeAgreed: true,
    });
    expect(saved.order?.id).toBe('o1');
    expect(saved.cancelled).toBe(false);
    const req = calls['saveMyOrder'][0] as SaveMyOrderRequest;
    expect(req.groupBuyId).toBe('gb');
    expect(req.items.map((i) => [i.specId, i.quantity])).toEqual([['s', 2]]);
    expect(req.contact?.handle).toBe('@me');
    expect(req.pickup?.type).toBe(PickupType.SELF);
    expect(req.noticeAgreed).toBe(true);

    cancel = true;
    const gone = await service.saveMyOrder({
      groupBuyId: 'gb',
      items: [{ specId: 's', quantity: 0 }],
      contact: {},
    });
    expect(gone).toEqual({ order: undefined, cancelled: true });
    expect((calls['saveMyOrder'][1] as SaveMyOrderRequest).noticeAgreed).toBe(false);
  });

  it('sets the pickup or only reports the store system filled in', async () => {
    const { service, calls } = setup({ updateMyPickup: () => ({ order: order('o1') }) });
    await service.updateMyPickup('o1', { type: PickupType.HOME, address: '台北' });
    await service.updateMyPickup('o1', undefined, true);
    const [first, second] = calls['updateMyPickup'] as UpdateMyPickupRequest[];
    expect(first.pickup?.address).toBe('台北');
    expect(first.externalDone).toBe(false);
    expect(second.pickup).toBeUndefined();
    expect(second.externalDone).toBe(true);
  });

  it('sends payments with their time and returns the order', async () => {
    const respond = () => ({ order: order('o1') });
    const { service, calls } = setup({
      addMyPayment: respond,
      updateMyPayment: respond,
      deleteMyPayment: respond,
      cancelOrder: () => ({}),
    });
    const paidAt = new Date('2026-12-01T09:00:00Z');
    const o = await service.addMyPayment('o1', {
      method: PaymentMethod.TRANSFER,
      accountLast5: '12345',
      amount: 250n,
      paidAt,
    });
    expect(o.id).toBe('o1');
    const add = calls['addMyPayment'][0] as AddMyPaymentRequest;
    expect(add.orderId).toBe('o1');
    expect(add.payment?.method).toBe(PaymentMethod.TRANSFER);
    expect(add.payment?.accountLast5).toBe('12345');
    expect(add.payment?.amount).toBe(250n);
    const at = add.payment?.paidAt;
    expect(at && timestampDate(at)).toEqual(paidAt);

    await service.updateMyPayment('p1', { method: PaymentMethod.CASH, amount: 10n, paidAt });
    const upd = calls['updateMyPayment'][0] as UpdateMyPaymentRequest;
    expect(upd.paymentId).toBe('p1');
    expect(upd.payment?.accountLast5).toBe('');

    await service.deleteMyPayment('p1');
    expect((calls['deleteMyPayment'][0] as DeleteMyPaymentRequest).paymentId).toBe('p1');
    await service.cancelOrder('o1');
    expect((calls['cancelOrder'][0] as CancelOrderRequest).orderId).toBe('o1');
  });

  it('passes the server refusal on', async () => {
    const { service } = setup({
      cancelOrder: () => {
        throw new ConnectError('團購已經不是開放中，不能取消', Code.FailedPrecondition);
      },
    });
    await expect(service.cancelOrder('o1')).rejects.toThrow('不能取消');
  });
});

describe('GroupBuyService template wrappers (the sysadmin page)', () => {
  function setup() {
    const createRate = vi.fn<(req: CreateRateRoundingTemplateRequest) => unknown>((req) => ({
      template: create(RateRoundingTemplateSchema, {
        name: req.template?.name,
        id: 'new-rate',
      }),
    }));
    const updateRate = vi.fn<(req: UpdateRateRoundingTemplateRequest) => unknown>((req) => ({
      template: req.template,
    }));
    const deleteRate = vi.fn<(req: DeleteRateRoundingTemplateRequest) => unknown>(() => ({}));
    const createSpec = vi.fn<(req: CreateSpecTemplateRequest) => unknown>((req) => ({
      template: create(SpecTemplateSchema, { name: req.template?.name, id: 'new-spec' }),
    }));
    const updateSpec = vi.fn<(req: UpdateSpecTemplateRequest) => unknown>((req) => ({
      template: req.template,
    }));
    const deleteSpec = vi.fn<(req: DeleteSpecTemplateRequest) => unknown>(() => ({}));
    const transport = createRouterTransport((router) => {
      router.service(GroupBuyServiceDef, {
        createRateRoundingTemplate: createRate as never,
        updateRateRoundingTemplate: updateRate as never,
        deleteRateRoundingTemplate: deleteRate as never,
        createSpecTemplate: createSpec as never,
        updateSpecTemplate: updateSpec as never,
        deleteSpecTemplate: deleteSpec as never,
      });
    });
    TestBed.configureTestingModule({
      providers: [{ provide: TransportToken, useValue: transport }],
    });
    return {
      service: TestBed.inject(GroupBuyService),
      createRate,
      updateRate,
      deleteRate,
      createSpec,
      updateSpec,
      deleteSpec,
    };
  }

  const rate = {
    name: '日本代購',
    sourceCurrency: 'JPY',
    exchangeRate: '0.2150',
    rounding: { method: RoundingMethod.CEIL, digit: 1 },
  };

  it('creates a rate template with the rate as the string it was given', async () => {
    const { service, createRate } = setup();
    const made = await service.createRateRoundingTemplate(rate);
    expect(made.id).toBe('new-rate');
    const sent = createRate.mock.calls[0][0].template;
    expect(sent).toMatchObject({
      name: '日本代購',
      sourceCurrency: 'JPY',
      exchangeRate: '0.2150',
      rounding: { method: RoundingMethod.CEIL, digit: 1 },
    });
    expect(sent?.id).toBe('');
  });

  it('updates a rate template under its id, every field again', async () => {
    const { service, updateRate } = setup();
    await service.updateRateRoundingTemplate('r1', rate);
    const sent = updateRate.mock.calls[0][0].template;
    expect(sent?.id).toBe('r1');
    expect(sent?.exchangeRate).toBe('0.2150');
    expect(sent?.rounding?.digit).toBe(1);
  });

  it('deletes a rate template by id', async () => {
    const { service, deleteRate } = setup();
    await service.deleteRateRoundingTemplate('r1');
    expect(deleteRate.mock.calls[0][0].id).toBe('r1');
  });

  it('creates, updates and deletes a spec template with the names in order', async () => {
    const { service, createSpec, updateSpec, deleteSpec } = setup();
    expect(
      (await service.createSpecTemplate({ name: '尺寸', specNames: ['XL', 'S', 'M'] })).id,
    ).toBe('new-spec');
    expect(createSpec.mock.calls[0][0].template).toMatchObject({
      name: '尺寸',
      specNames: ['XL', 'S', 'M'],
    });
    await service.updateSpecTemplate('s1', { name: '尺寸', specNames: ['M', 'S'] });
    expect(updateSpec.mock.calls[0][0].template).toMatchObject({
      id: 's1',
      specNames: ['M', 'S'],
    });
    await service.deleteSpecTemplate('s1');
    expect(deleteSpec.mock.calls[0][0].id).toBe('s1');
  });

  it('treats an answer without a template as an error', async () => {
    const transport = createRouterTransport((router) => {
      router.service(GroupBuyServiceDef, {
        createRateRoundingTemplate: (() => ({})) as never,
        createSpecTemplate: (() => ({})) as never,
      });
    });
    TestBed.configureTestingModule({
      providers: [{ provide: TransportToken, useValue: transport }],
    });
    const service = TestBed.inject(GroupBuyService);
    await expect(service.createRateRoundingTemplate(rate)).rejects.toThrow();
    await expect(service.createSpecTemplate({ name: 'a', specNames: ['b'] })).rejects.toThrow();
  });
});

describe('GroupBuyService pickup code', () => {
  it('looks the order up by its code', async () => {
    const asked = vi.fn((req: { code: string }) => ({ groupBuyId: 'g1', orderId: req.code }));
    const transport = createRouterTransport((router) => {
      router.service(GroupBuyServiceDef, { getOrderByPickupCode: asked as never });
    });
    TestBed.configureTestingModule({
      providers: [{ provide: TransportToken, useValue: transport }],
    });
    const found = await TestBed.inject(GroupBuyService).orderByPickupCode('code-9');
    expect(found).toMatchObject({ groupBuyId: 'g1', orderId: 'code-9' });
  });
});

describe('GroupBuyService VIP list', () => {
  it('marks the users the server says deleted their account (VP-07)', async () => {
    const transport = createRouterTransport((router) => {
      router.service(GroupBuyServiceDef, {
        listGroupBuyVips: () => ({
          users: [
            { id: 'a', displayName: '已刪除的使用者' },
            { id: 'b', displayName: '阿華' },
          ],
          pageInfo: { total: 2 },
          deletedUserIds: ['b'],
        }),
      });
    });
    TestBed.configureTestingModule({
      providers: [{ provide: TransportToken, useValue: transport }],
    });

    const vips = await TestBed.inject(GroupBuyService).listVips('g1');

    expect(vips.map((u) => [u.id, u.deleted])).toEqual([
      ['a', false],
      ['b', true],
    ]);
  });
});

describe('GroupBuyService bundles', () => {
  function setup() {
    const calls = { list: [] as unknown[], cancel: [] as unknown[], save: [] as unknown[] };
    const transport = createRouterTransport((router) => {
      router.service(GroupBuyServiceDef, {
        listBundles: (req) => {
          calls.list.push(req);
          return {
            bundles: [{ id: req.page?.offset ? 'b2' : 'b1' }],
            pageInfo: { total: 2 },
          };
        },
        cancelMyBundle: (req) => {
          calls.cancel.push(req);
          return { orderCancelled: true };
        },
        saveMyOrder: (req) => {
          calls.save.push(req);
          return {};
        },
      });
    });
    TestBed.configureTestingModule({
      providers: [{ provide: TransportToken, useValue: transport }],
    });
    return { service: TestBed.inject(GroupBuyService), calls };
  }

  it('reads every page of a product’s bundles', async () => {
    const { service, calls } = setup();
    expect((await service.listBundles('g1', 'box')).map((b) => b.id)).toEqual(['b1', 'b2']);
    expect(calls.list).toEqual([
      expect.objectContaining({ groupBuyId: 'g1', productId: 'box' }),
      expect.objectContaining({ groupBuyId: 'g1', productId: 'box' }),
    ]);
  });

  it('cancels a bundle by its ID and says whether the order went', async () => {
    const { service, calls } = setup();
    expect(await service.cancelMyBundle('b1')).toEqual({ order: undefined, cancelled: true });
    expect(calls.cancel).toEqual([expect.objectContaining({ bundleId: 'b1' })]);
  });

  it('sends new bundles and the bundle of a claim with a save', async () => {
    const { service, calls } = setup();
    await service.saveMyOrder({
      groupBuyId: 'g1',
      items: [{ specId: 'a', bundleId: 'b1', quantity: 1 }],
      openBundles: [{ id: 'new', productId: 'box', pieces: [{ specId: 'b', quantity: 2 }] }],
      contact: { platform: ContactPlatform.LINE, handle: 'x' },
    });
    const req = calls.save[0] as SaveMyOrderRequest;
    expect(req.items).toEqual([
      expect.objectContaining({ specId: 'a', bundleId: 'b1', quantity: 1 }),
    ]);
    expect(req.openBundles).toEqual([
      expect.objectContaining({
        id: 'new',
        productId: 'box',
        pieces: [expect.objectContaining({ specId: 'b', quantity: 2 })],
      }),
    ]);
  });
});
