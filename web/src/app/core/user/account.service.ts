import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { inject, Injectable } from '@angular/core';
import { createClient } from '@connectrpc/connect';
import { ContactPlatform, ContactSchema, type Contact } from '../api/gen/buygo/v1/common_pb';
import {
  type AcceptManagerInviteResponse,
  type AccessToken,
  type CreateAccessTokenResponse,
  type DeletionBlocker,
  type GetManagerInviteResponse,
  type LoginProvider,
  type NotificationClass,
  UserService,
} from '../api/gen/buygo/v1/user_pb';
import { AuthService } from '../auth/auth.service';
import { readAllPages } from '../api/read-all-pages';
import { TransportToken } from '../providers/transport.token';

export interface ContactInput {
  platform: ContactPlatform;
  handle: string;
  note?: string;
}

/**
 * The signed-in user's own account: profile, login methods and access
 * tokens (UserService). Profile changes go back into AuthService, which owns
 * the one copy of `Me`; the token list is the screen's to hold.
 */
@Injectable({ providedIn: 'root' })
export class AccountService {
  private readonly auth = inject(AuthService);
  private readonly client = createClient(UserService, inject(TransportToken));

  /** Saves the display name and default contact (platform UNSPECIFIED clears it). */
  async updateMe(displayName: string, contact: ContactInput): Promise<void> {
    const defaultContact: Contact | undefined =
      contact.platform === ContactPlatform.UNSPECIFIED
        ? undefined
        : create(ContactSchema, {
            platform: contact.platform,
            handle: contact.handle,
            note: contact.note ?? '',
          });
    const res = await this.client.updateMe({ displayName, defaultContact });
    if (res.me) this.auth.setUser(res.me);
  }

  /** Removes one login method; the backend refuses the last one (FailedPrecondition). */
  async unlinkIdentity(provider: LoginProvider): Promise<void> {
    const res = await this.client.unlinkIdentity({ provider });
    if (res.me) this.auth.setUser(res.me);
  }

  /**
   * Sends a confirmation letter; '' means the address already waiting, or else
   * the current unconfirmed one.
   */
  async requestEmailConfirmation(email: string): Promise<void> {
    const res = await this.client.requestEmailConfirmation({ email });
    if (res.me) this.auth.setUser(res.me);
  }

  /** Uses the link of a confirmation letter; NotFound when it is not mine or no longer works. */
  async confirmEmail(token: string): Promise<void> {
    const res = await this.client.confirmEmail({ token });
    if (res.me) this.auth.setUser(res.me);
  }

  async updateNotificationSettings(activity: boolean, deadline: boolean): Promise<void> {
    const res = await this.client.updateNotificationSettings({
      notifyActivity: activity,
      notifyDeadline: deadline,
    });
    if (res.me) this.auth.setUser(res.me);
  }

  /** From the link at the foot of a letter; needs no login. */
  async turnOffNotifications(token: string, notificationClass: NotificationClass): Promise<void> {
    await this.client.turnOffNotifications({ token, notificationClass });
  }

  async listAccessTokens(): Promise<AccessToken[]> {
    return readAllPages(async (page) => {
      const res = await this.client.listAccessTokens({ page });
      return { rows: res.tokens, total: res.pageInfo?.total };
    });
  }

  /** The response carries the plaintext, which exists nowhere else. */
  createAccessToken(name: string, expiresAt: Date): Promise<CreateAccessTokenResponse> {
    return this.client.createAccessToken({ name, expiresAt: timestampFromDate(expiresAt) });
  }

  async revokeAccessToken(id: string): Promise<void> {
    await this.client.revokeAccessToken({ id });
  }

  /** What an invite is for and who sent it, without using it up; any dead link is NotFound. */
  getManagerInvite(token: string): Promise<GetManagerInviteResponse> {
    return this.client.getManagerInvite({ token });
  }

  /** Makes me a manager of what the invite is for; a used or revoked invite is FailedPrecondition or NotFound. */
  acceptManagerInvite(token: string): Promise<AcceptManagerInviteResponse> {
    return this.client.acceptManagerInvite({ token });
  }

  /** What keeps me from deleting myself (AU-16, AU-17); empty when nothing does. */
  async getMyDeletionBlockers(): Promise<DeletionBlocker[]> {
    return (await this.client.getMyDeletionBlockers({})).blockers;
  }

  /** Deletes me for good; the caller then ends the session with AuthService.leaveDeleted. */
  async deleteMe(confirmDisplayName: string): Promise<void> {
    await this.client.deleteMe({ confirmDisplayName });
  }
}
