import { timestampDate } from '@bufbuild/protobuf/wkt';
import { LifecycleStatus } from '../../../core/api/gen/buygo/v1/common_pb';
import type { ManagerGroupBuy } from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import { STATUS_TONES, type UiTagTone } from '../../../shared/ui/tag/tag';
import { formatTaipeiDeadline } from '../../../shared/utils/taipei-time';

const HOUR_MS = 3_600_000;
const DAY_MS = 24 * HOUR_MS;

const STATUS_LABELS: Partial<Record<LifecycleStatus, keyof typeof STATUS_TONES.groupBuy>> = {
  [LifecycleStatus.DRAFT]: '草稿',
  [LifecycleStatus.OPEN]: '開放中',
  [LifecycleStatus.CLOSED]: '已截止',
  [LifecycleStatus.ARCHIVED]: '已封存',
};

export interface PendingTag {
  text: string;
  tone: UiTagTone;
}

/** What one line of 我經營的 shows for a group buy, all derived from ManagerGroupBuy. */
export interface GroupBuyRow {
  id: string;
  name: string;
  statusLabel: string;
  statusTone: UiTagTone;
  deadlineText: string;
  /** 創建者 or 管理員. */
  identity: string;
  orders: string;
  pending: PendingTag[];
}

/** The tag for a group buy's effective_status, which already counts the deadline (GB-03). */
export function groupBuyStatus(status: LifecycleStatus | undefined): {
  label: keyof typeof STATUS_TONES.groupBuy;
  tone: UiTagTone;
} {
  const label = STATUS_LABELS[status ?? LifecycleStatus.UNSPECIFIED] ?? '草稿';
  return { label, tone: STATUS_TONES.groupBuy[label] };
}

export function toGroupBuyRow(item: ManagerGroupBuy, now: Date): GroupBuyRow {
  const gb = item.groupBuy;
  const { label } = groupBuyStatus(gb?.effectiveStatus);
  const pending: PendingTag[] = [];
  if (item.pendingPaymentCount > 0) {
    pending.push({ text: `${item.pendingPaymentCount} 筆付款待確認`, tone: 'warn' });
  }
  if (item.deliverableOrderCount > 0) {
    pending.push({ text: `${item.deliverableOrderCount} 人有貨可出`, tone: 'warn' });
  }
  if (pending.length === 0) pending.push({ text: '沒有', tone: 'neutral' });
  const deadline = gb?.settings?.deadline ? timestampDate(gb.settings.deadline) : undefined;
  return {
    id: gb?.id ?? '',
    name: gb?.settings?.title ?? '',
    statusLabel: label,
    statusTone: STATUS_TONES.groupBuy[label],
    deadlineText: deadlineText(label, deadline, now),
    identity: gb?.isCreator ? '創建者' : '管理員',
    orders: `${item.orderCount} 人 · ${item.itemQuantity} 件`,
    pending,
  };
}

/** 「還有 15 天 · 11/30（一）23:59 截止」 while open, otherwise just the deadline. */
export function deadlineText(statusLabel: string, deadline: Date | undefined, now: Date): string {
  if (!deadline) return '沒有截止時間';
  const text = `${formatTaipeiDeadline(deadline, now)} 截止`;
  const left = deadline.getTime() - now.getTime();
  if (statusLabel !== '開放中' || left <= 0) return text;
  const remaining =
    left >= DAY_MS
      ? `還有 ${Math.floor(left / DAY_MS)} 天`
      : `還有 ${Math.ceil(left / HOUR_MS)} 小時`;
  return `${remaining} · ${text}`;
}
