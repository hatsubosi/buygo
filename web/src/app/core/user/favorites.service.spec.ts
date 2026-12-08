import { TestBed } from '@angular/core/testing';
import { createRouterTransport } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import { UserService } from '../api/gen/buygo/v1/user_pb';
import { TransportToken } from '../providers/transport.token';
import { FavoritesService } from './favorites.service';

describe('FavoritesService', () => {
  it('lists, adds, removes and looks up users', async () => {
    const spies = {
      listFavoriteManagers: vi.fn(() => ({ users: [{ id: 'u2', displayName: 'Mia' }] })),
      addFavoriteManager: vi.fn(() => ({})),
      removeFavoriteManager: vi.fn(() => ({})),
      lookupUser: vi.fn(() => ({ user: { id: 'u3', displayName: '阿華' } })),
    };
    const transport = createRouterTransport((router) => {
      router.service(UserService, spies as never);
    });
    TestBed.configureTestingModule({
      providers: [{ provide: TransportToken, useValue: transport }],
    });
    const service = TestBed.inject(FavoritesService);
    expect((await service.list()).map((u) => u.displayName)).toEqual(['Mia']);
    await service.add('u2');
    await service.remove('u2');
    expect((await service.lookupUser('u3'))?.displayName).toBe('阿華');
    expect(spies.addFavoriteManager.mock.calls[0]).toEqual([
      expect.objectContaining({ userId: 'u2' }),
      expect.anything(),
    ]);
    expect(spies.removeFavoriteManager.mock.calls[0]).toEqual([
      expect.objectContaining({ userId: 'u2' }),
      expect.anything(),
    ]);
    expect(spies.lookupUser.mock.calls[0]).toEqual([
      expect.objectContaining({ userId: 'u3' }),
      expect.anything(),
    ]);
  });
});
