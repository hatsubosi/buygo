import { inject, Injectable } from '@angular/core';
import { createClient } from '@connectrpc/connect';
import { type Announcement, UserService } from '../api/gen/buygo/v1/user_pb';
import { TransportToken } from '../providers/transport.token';

/** Announcements one request reads (the server's cap). */
export const ANNOUNCEMENT_PAGE_SIZE = 200;

/** What a create or an update sends; an update replaces every field. */
export interface AnnouncementWrite {
  title: string;
  body: string;
  pinned: boolean;
  startsAt: NonNullable<Announcement['startsAt']>;
  /** Unset means it never ends. */
  endsAt?: Announcement['endsAt'];
}

/** Sysadmin announcements (UserService.ListAnnouncements with include_inactive, Create, Update, Delete). */
@Injectable({ providedIn: 'root' })
export class AdminAnnouncementsService {
  private readonly client = createClient(UserService, inject(TransportToken));

  /** Every announcement, also those not started or ended, in the server's order. */
  async list(): Promise<{ rows: Announcement[]; total: number }> {
    const res = await this.client.listAnnouncements({
      page: { limit: ANNOUNCEMENT_PAGE_SIZE },
      includeInactive: true,
    });
    return { rows: res.announcements, total: res.pageInfo?.total ?? res.announcements.length };
  }

  async create(input: AnnouncementWrite): Promise<Announcement | undefined> {
    return (await this.client.createAnnouncement({ ...input })).announcement;
  }

  async update(id: string, input: AnnouncementWrite): Promise<Announcement | undefined> {
    return (await this.client.updateAnnouncement({ id, ...input })).announcement;
  }

  async delete(id: string): Promise<void> {
    await this.client.deleteAnnouncement({ id });
  }
}
