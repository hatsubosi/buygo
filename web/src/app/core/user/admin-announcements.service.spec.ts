import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { createRouterTransport } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import {
  AnnouncementSchema,
  type CreateAnnouncementRequest,
  type DeleteAnnouncementRequest,
  type ListAnnouncementsRequest,
  type UpdateAnnouncementRequest,
  UserService,
} from '../api/gen/buygo/v1/user_pb';
import { TransportToken } from '../providers/transport.token';
import { AdminAnnouncementsService } from './admin-announcements.service';

describe('AdminAnnouncementsService', () => {
  function setup() {
    const listAnnouncements = vi.fn((_req: ListAnnouncementsRequest) => ({
      announcements: [
        create(AnnouncementSchema, { id: 'b', title: '置頂', pinned: true }),
        create(AnnouncementSchema, { id: 'a', title: '一般' }),
      ],
      pageInfo: { total: 7 },
    }));
    const createAnnouncement = vi.fn((req: CreateAnnouncementRequest) => ({
      announcement: create(AnnouncementSchema, { id: 'n', title: req.title }),
    }));
    const updateAnnouncement = vi.fn((req: UpdateAnnouncementRequest) => ({
      announcement: create(AnnouncementSchema, { id: req.id, title: req.title }),
    }));
    const deleteAnnouncement = vi.fn((_req: DeleteAnnouncementRequest) => ({}));
    const transport = createRouterTransport((router) => {
      router.service(UserService, {
        listAnnouncements,
        createAnnouncement,
        updateAnnouncement,
        deleteAnnouncement,
      });
    });
    TestBed.configureTestingModule({
      providers: [{ provide: TransportToken, useValue: transport }],
    });
    return {
      service: TestBed.inject(AdminAnnouncementsService),
      listAnnouncements,
      createAnnouncement,
      updateAnnouncement,
      deleteAnnouncement,
    };
  }

  const startsAt = timestampFromDate(new Date('2026-12-12T02:00:00Z'));

  it('lists with include_inactive, in the server order, and returns the total', async () => {
    const { service, listAnnouncements } = setup();
    const res = await service.list();
    expect(listAnnouncements.mock.calls[0][0]).toMatchObject({
      includeInactive: true,
      page: { limit: 200 },
    });
    expect(res.rows.map((a) => a.id)).toEqual(['b', 'a']);
    expect(res.total).toBe(7);
  });

  it('creates with every field and no end when there is none', async () => {
    const { service, createAnnouncement } = setup();
    await service.create({ title: '新', body: '內文', pinned: true, startsAt });
    const req = createAnnouncement.mock.calls[0][0];
    expect(req).toMatchObject({ title: '新', body: '內文', pinned: true });
    expect(req.startsAt).toMatchObject({ seconds: startsAt.seconds });
    expect(req.endsAt).toBeUndefined();
  });

  it('updates by id and sends the end it is given', async () => {
    const { service, updateAnnouncement } = setup();
    const endsAt = timestampFromDate(new Date('2026-12-13T02:00:00Z'));
    await service.update('a', { title: '改', body: '', pinned: false, startsAt, endsAt });
    const req = updateAnnouncement.mock.calls[0][0];
    expect(req.id).toBe('a');
    expect(req.endsAt).toMatchObject({ seconds: endsAt.seconds });
  });

  it('deletes by id', async () => {
    const { service, deleteAnnouncement } = setup();
    await service.delete('a');
    expect(deleteAnnouncement.mock.calls[0][0].id).toBe('a');
  });
});
