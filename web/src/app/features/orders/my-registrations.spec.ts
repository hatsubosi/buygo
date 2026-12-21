import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';

import { LifecycleStatus, PaymentStatus } from '../../core/api/gen/buygo/v1/common_pb';
import { EventSchema, RegistrationSchema } from '../../core/api/gen/buygo/v1/event_pb';
import { TodoKind, TodoSchema } from '../../core/api/gen/buygo/v1/user_pb';
import { statusTag } from '../event/event-page';
import { registrationCards } from './my-registrations';

const NOW = new Date('2026-12-08T04:00:00Z');
const DAY = 24 * 60 * 60 * 1000;

function reg(status: LifecycleStatus, deadlineMs?: number) {
  return create(RegistrationSchema, {
    id: 'r1',
    eventId: 'e1',
    eventTitle: '桌遊聚會',
    eventStatus: status,
    eventRegistrationDeadline: deadlineMs ? timestampFromDate(new Date(deadlineMs)) : undefined,
    items: [{ itemName: '入場', quantity: 1 }],
    summary: { status: PaymentStatus.UNPAID, payable: 400n, difference: 400n },
  });
}

const tagOf = (status: LifecycleStatus, deadlineMs?: number) =>
  registrationCards([reg(status, deadlineMs)], [], NOW)[0].groupBuyTag;

describe('registrationCards', () => {
  it('tags from the status the registration carries, with no event list', () => {
    expect(tagOf(LifecycleStatus.OPEN, +NOW + 15 * DAY + 1000)).toEqual({
      label: '開放中 · 還有 15 天',
      tone: 'selected',
    });
    expect(tagOf(LifecycleStatus.OPEN)).toEqual({ label: '開放中', tone: 'selected' });
    expect(tagOf(LifecycleStatus.CLOSED)).toEqual({ label: '已截止', tone: 'closed' });
    expect(tagOf(LifecycleStatus.ARCHIVED)).toEqual({ label: '已封存', tone: 'neutral' });
  });

  it('says 已截止 for an open event whose deadline passed on this device', () => {
    expect(tagOf(LifecycleStatus.OPEN, +NOW - 1000)).toEqual({ label: '已截止', tone: 'closed' });
  });

  it('turns amber in the last 24 hours', () => {
    expect(tagOf(LifecycleStatus.OPEN, +NOW + 5 * 60 * 60 * 1000).tone).toBe('warn');
  });

  it('gives the same tag as the event page for the same status and deadline', () => {
    for (const status of [
      LifecycleStatus.DRAFT,
      LifecycleStatus.OPEN,
      LifecycleStatus.CLOSED,
      LifecycleStatus.ARCHIVED,
    ]) {
      for (const deadlineMs of [undefined, +NOW + 2 * DAY, +NOW - DAY]) {
        const ev = create(EventSchema, {
          effectiveStatus: status,
          settings: {
            registrationDeadline: deadlineMs ? timestampFromDate(new Date(deadlineMs)) : undefined,
          },
        });
        expect(tagOf(status, deadlineMs)).toEqual(statusTag(ev, NOW));
      }
    }
  });

  it('tags an unpaid registration 待確認 while its report waits', () => {
    const plain = reg(LifecycleStatus.OPEN);
    expect(registrationCards([plain], [], NOW)[0].payTag).toEqual({
      label: '尚未付款',
      tone: 'neutral',
    });
    const reported = create(RegistrationSchema, {
      id: 'r2',
      eventId: 'e1',
      summary: {
        status: PaymentStatus.UNPAID,
        payable: 400n,
        difference: 400n,
        pendingAmount: 400n,
      },
    });
    expect(registrationCards([reported], [], NOW)[0].payTag).toEqual({
      label: '待確認',
      tone: 'selected',
    });
  });

  it('carries the cover of the event, and none when it has none', () => {
    const withCover = create(RegistrationSchema, {
      eventId: 'e9',
      eventCoverImageUrl: 'https://img.example.com/covers/e9.webp',
    });
    const [card] = registrationCards([withCover], [], NOW);
    expect(card.cover).toBe('https://img.example.com/covers/e9.webp');
    expect(card.coverId).toBe('e9');
    expect(registrationCards([reg(LifecycleStatus.OPEN)], [], NOW)[0].cover).toBe('');
  });

  it('matches todos to registrations by event and keeps the server order', () => {
    const second = create(RegistrationSchema, { id: 'r2', eventId: 'e2', eventTitle: '講座' });
    const cards = registrationCards(
      [reg(LifecycleStatus.OPEN), second],
      [create(TodoSchema, { kind: TodoKind.PAY_DIFFERENCE, eventId: 'e1', amount: 400n })],
      NOW,
    );
    expect(cards.map((c) => c.id)).toEqual(['r1', 'r2']);
    expect(cards[0].actions).toEqual(['請付款 NT$400']);
    expect(cards[1].actions).toEqual([]);
  });
});
