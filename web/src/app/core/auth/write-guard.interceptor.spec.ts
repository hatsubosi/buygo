import { Injector } from '@angular/core';
import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import { GroupBuyService } from '../api/gen/buygo/v1/groupbuy_pb';
import { UserService } from '../api/gen/buygo/v1/user_pb';
import { AuthService } from './auth.service';
import { isWrite, writeGuardInterceptor } from './write-guard.interceptor';

function setup(beforeWrite: () => Promise<void>) {
  const auth = { beforeWrite: vi.fn(beforeWrite) };
  const injector = Injector.create({ providers: [{ provide: AuthService, useValue: auth }] });
  const saveMyOrder = vi.fn().mockResolvedValue({});
  const getGroupBuy = vi.fn().mockResolvedValue({});
  const getMe = vi.fn().mockResolvedValue({});
  const transport = createRouterTransport(
    (router) => {
      router.service(GroupBuyService, {
        saveMyOrder: saveMyOrder as never,
        getGroupBuy: getGroupBuy as never,
      });
      router.service(UserService, { getMe: getMe as never });
    },
    { transport: { interceptors: [writeGuardInterceptor(injector)] } },
  );
  return {
    auth,
    saveMyOrder,
    getGroupBuy,
    getMe,
    groupBuys: createClient(GroupBuyService, transport),
    users: createClient(UserService, transport),
  };
}

describe('writeGuardInterceptor (frontend.md 登入狀態)', () => {
  it('does not send a write while the session is someone other than the tab shows', async () => {
    const refusal = new ConnectError('另一位使用者已登入', Code.Aborted);
    const t = setup(() => Promise.reject(refusal));
    await expect(t.groupBuys.saveMyOrder({ groupBuyId: 'gb' })).rejects.toMatchObject({
      code: Code.Aborted,
    });
    expect(t.auth.beforeWrite).toHaveBeenCalledTimes(1);
    expect(t.saveMyOrder).not.toHaveBeenCalled();
  });

  it('sends a write once the auth service lets it go', async () => {
    const t = setup(() => Promise.resolve());
    await t.groupBuys.saveMyOrder({ groupBuyId: 'gb' });
    expect(t.saveMyOrder).toHaveBeenCalledTimes(1);
  });

  it('lets reads and GetMe through without asking', async () => {
    const t = setup(() => Promise.reject(new ConnectError('no', Code.Aborted)));
    await t.groupBuys.getGroupBuy({ id: 'gb' });
    await t.users.getMe({});
    expect(t.getGroupBuy).toHaveBeenCalledTimes(1);
    expect(t.getMe).toHaveBeenCalledTimes(1);
    expect(t.auth.beforeWrite).not.toHaveBeenCalled();
  });

  it('counts every RPC but Get, List and Preview as a write', () => {
    for (const name of ['GetMe', 'ListGroupBuys', 'PreviewCostShare']) {
      expect(isWrite(name)).toBe(false);
    }
    for (const name of ['SaveMyOrder', 'AddMyPayment', 'UpdateMe', 'DeleteMe', 'UploadImage']) {
      expect(isWrite(name)).toBe(true);
    }
  });
});
