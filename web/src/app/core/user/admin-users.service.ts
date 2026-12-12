import { inject, Injectable } from '@angular/core';
import { createClient } from '@connectrpc/connect';
import { type AdminUser, UserRole, UserService } from '../api/gen/buygo/v1/user_pb';
import { TransportToken } from '../providers/transport.token';

export interface UserListQuery {
  query: string;
  /** UNSPECIFIED = every role. */
  role: UserRole;
  /** Only suspended users (the 已停權 filter). */
  suspendedOnly: boolean;
  limit: number;
  offset: number;
}

export interface UserListPage {
  users: AdminUser[];
  total: number;
}

/** Sysadmin user management (UserService.ListUsers, UpdateUserRole, SetUserSuspended). */
@Injectable({ providedIn: 'root' })
export class AdminUsersService {
  private readonly client = createClient(UserService, inject(TransportToken));

  async list(q: UserListQuery): Promise<UserListPage> {
    const res = await this.client.listUsers({
      page: { limit: q.limit, offset: q.offset },
      query: q.query,
      role: q.role,
      suspendedOnly: q.suspendedOnly,
    });
    return { users: res.users, total: res.pageInfo?.total ?? res.users.length };
  }

  /** Returns the user as saved; the backend refuses changing yourself (FailedPrecondition). */
  async updateRole(userId: string, role: UserRole): Promise<AdminUser | undefined> {
    return (await this.client.updateUserRole({ userId, role })).user;
  }

  async setSuspended(userId: string, suspended: boolean): Promise<AdminUser | undefined> {
    return (await this.client.setUserSuspended({ userId, suspended })).user;
  }
}
