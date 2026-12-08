import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { Code, ConnectError, createRouterTransport } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import {
  GroupBuySchema,
  GroupBuyService as GroupBuyServiceDef,
  type ListManagerGroupBuysRequest,
  ManagerGroupBuySchema,
} from '../api/gen/buygo/v1/groupbuy_pb';
import { TransportToken } from '../providers/transport.token';
import { GroupBuyService, MANAGER_PAGE_SIZE } from './groupbuy.service';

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
