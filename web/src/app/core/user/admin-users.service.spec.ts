import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { createRouterTransport } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import {
  AdminUserSchema,
  type ListUsersRequest,
  UserRole,
  UserService,
} from '../api/gen/buygo/v1/user_pb';
import { TransportToken } from '../providers/transport.token';
import { AdminUsersService } from './admin-users.service';

describe('AdminUsersService', () => {
  function setup() {
    const listUsers = vi.fn((req: ListUsersRequest) => ({
      users: [create(AdminUserSchema, { id: 'u2', displayName: '小明', role: req.role })],
      pageInfo: { total: 41 },
    }));
    const updateUserRole = vi.fn((req: { userId: string; role: UserRole }) => ({
      user: create(AdminUserSchema, { id: req.userId, role: req.role }),
    }));
    const setUserSuspended = vi.fn((_req: { userId: string; suspended: boolean }) => ({
      user: create(AdminUserSchema, { id: 'u2' }),
    }));
    const transport = createRouterTransport((router) => {
      router.service(UserService, { listUsers, updateUserRole, setUserSuspended });
    });
    TestBed.configureTestingModule({
      providers: [{ provide: TransportToken, useValue: transport }],
    });
    return {
      users: TestBed.inject(AdminUsersService),
      listUsers,
      updateUserRole,
      setUserSuspended,
    };
  }

  it('sends the page, query and role, and returns the total', async () => {
    const { users, listUsers } = setup();
    const page = await users.list({
      query: '小',
      role: UserRole.ORGANIZER,
      suspendedOnly: true,
      limit: 20,
      offset: 40,
    });
    const req = listUsers.mock.calls[0][0];
    expect(req.page).toMatchObject({ limit: 20, offset: 40 });
    expect(req.query).toBe('小');
    expect(req.role).toBe(UserRole.ORGANIZER);
    expect(req.suspendedOnly).toBe(true);
    expect(page.total).toBe(41);
    expect(page.users).toHaveLength(1);
  });

  it('does not ask for suspended users only unless told to', async () => {
    const { users, listUsers } = setup();
    await users.list({
      query: '',
      role: UserRole.UNSPECIFIED,
      suspendedOnly: false,
      limit: 20,
      offset: 0,
    });
    expect(listUsers.mock.calls[0][0].suspendedOnly).toBe(false);
  });

  it('returns the user as saved after a role change or suspension', async () => {
    const { users, updateUserRole, setUserSuspended } = setup();
    const saved = await users.updateRole('u2', UserRole.ORGANIZER);
    expect(saved?.role).toBe(UserRole.ORGANIZER);
    expect(updateUserRole.mock.calls[0][0]).toMatchObject({ userId: 'u2' });
    await users.setSuspended('u2', true);
    expect(setUserSuspended.mock.calls[0][0]).toMatchObject({ userId: 'u2', suspended: true });
  });
});
