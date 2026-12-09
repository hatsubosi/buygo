import type { ManagerEvent } from '../../../core/api/gen/buygo/v1/event_pb';
import { STATUS_TONES } from '../../../shared/ui/tag/tag';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import type { Event } from '../../../core/api/gen/buygo/v1/event_pb';
import { deadlineText, groupBuyStatus, type PendingTag } from './group-buy-row';

/** What one line of 我經營的's 活動 shows, all from ManagerEvent (5-9). */
export interface EventRow {
  id: string;
  name: string;
  statusLabel: string;
  statusTone: PendingTag['tone'];
  deadlineText: string;
  /** 創建者 or 管理員. */
  identity: string;
  /** 「11 筆」 */
  registrations: string;
  pending: PendingTag[];
}

/** 「還有 2 天 · 12/18（五）23:59 截止報名」, or 「沒有報名截止時間」. */
export function eventDeadlineText(ev: Event, now: Date): string {
  const d = ev.settings?.registrationDeadline;
  if (!d) return '沒有報名截止時間';
  return `${deadlineText(groupBuyStatus(ev.effectiveStatus).label, timestampDate(d), now)}報名`;
}

export function toEventRow(item: ManagerEvent, now: Date): EventRow {
  const ev = item.event;
  const { label } = groupBuyStatus(ev?.effectiveStatus);
  const pending: PendingTag[] = [];
  if (item.pendingPaymentCount > 0) {
    pending.push({ text: `${item.pendingPaymentCount} 筆付款待確認`, tone: 'warn' });
  }
  for (const name of item.itemsBelowMinimum) {
    pending.push({ text: `${name}未達下限`, tone: 'warn' });
  }
  if (pending.length === 0) pending.push({ text: '沒有', tone: 'neutral' });
  return {
    id: ev?.id ?? '',
    name: ev?.settings?.title ?? '',
    statusLabel: label,
    statusTone: STATUS_TONES.groupBuy[label],
    deadlineText: ev ? eventDeadlineText(ev, now) : '',
    identity: ev?.isCreator ? '創建者' : '管理員',
    registrations: `${item.registrationCount} 筆`,
    pending,
  };
}
