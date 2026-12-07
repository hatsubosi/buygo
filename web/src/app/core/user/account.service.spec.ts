import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { createRouterTransport } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import { ContactPlatform } from '../api/gen/buygo/v1/common_pb';
import {
  LoginProvider,
  MeSchema,
  type UpdateMeRequest,
  UserService,
} from '../api/gen/buygo/v1/user_pb';
import { AuthService } from '../auth/auth.service';
import { TransportToken } from '../providers/transport.token';
import { AccountService } from './account.service';

describe('AccountService', () => {
  function setup() {
    const updateMe = vi.fn((req: UpdateMeRequest) => ({
      me: create(MeSchema, {
        id: 'u1',
        displayName: req.displayName,
        defaultContact: req.defaultContact,
      }),
    }));
    const unlinkIdentity = vi.fn(() => ({
      me: create(MeSchema, { id: 'u1', linkedProviders: [LoginProvider.LINE] }),
    }));
    const transport = createRouterTransport((router) => {
      router.service(UserService, { updateMe, unlinkIdentity });
    });
    TestBed.configureTestingModule({
      providers: [{ provide: TransportToken, useValue: transport }],
    });
    return { account: TestBed.inject(AccountService), auth: TestBed.inject(AuthService), updateMe };
  }

  it('puts the Me that UpdateMe returns into AuthService', async () => {
    const { account, auth } = setup();
    await account.updateMe('小安', { platform: ContactPlatform.LINE, handle: 'xiaoan' });
    expect(auth.user()?.displayName).toBe('小安');
    expect(auth.user()?.defaultContact?.handle).toBe('xiaoan');
  });

  it('sends no contact at all to clear it', async () => {
    const { account, updateMe } = setup();
    await account.updateMe('小安', { platform: ContactPlatform.UNSPECIFIED, handle: 'ignored' });
    expect(updateMe.mock.calls[0][0].defaultContact).toBeUndefined();
  });

  it('puts the Me that UnlinkIdentity returns into AuthService', async () => {
    const { account, auth } = setup();
    await account.unlinkIdentity(LoginProvider.DISCORD);
    expect(auth.user()?.linkedProviders).toEqual([LoginProvider.LINE]);
  });
});
