import { inject, Injectable } from '@angular/core';
import { createClient } from '@connectrpc/connect';
import type { UserRef } from '../api/gen/buygo/v1/common_pb';
import { UserService } from '../api/gen/buygo/v1/user_pb';
import { TransportToken } from '../providers/transport.token';

/**
 * The caller's favourite managers (FM-01 to FM-04), shared by group buys and
 * events, and LookupUser, which shows a name before a transfer. The screens
 * hold the answers.
 */
@Injectable({ providedIn: 'root' })
export class FavoritesService {
  private readonly client = createClient(UserService, inject(TransportToken));

  /** Ordered by display name, then by user ID. */
  async list(): Promise<UserRef[]> {
    return (await this.client.listFavoriteManagers({})).users;
  }

  /** Adding twice is not an error; the user must be a manager of something I created. */
  async add(userId: string): Promise<void> {
    await this.client.addFavoriteManager({ userId });
  }

  async remove(userId: string): Promise<void> {
    await this.client.removeFavoriteManager({ userId });
  }

  /** The name of a user ID (NotFound when there is no such user). */
  async lookupUser(userId: string): Promise<UserRef | undefined> {
    return (await this.client.lookupUser({ userId })).user;
  }
}
