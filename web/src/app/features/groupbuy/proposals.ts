import { LifecycleStatus } from '../../core/api/gen/buygo/v1/common_pb';
import {
  ProposalStatus,
  ProxyFeeKind,
  type GroupBuy,
  type Proposal,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { MAX_ITEM_QUANTITY } from '../../core/groupbuy/cart';
import { formatPrice, formatTwd, groupDigits } from '../../core/groupbuy/money-format';
import { STATUS_TONES, type UiTagTone } from '../../shared/ui/tag/tag';
import { parsePrice } from '../../shared/utils/amount';
import { HTTPS_LINK_MESSAGE, MAX_LINK_CHARS, isHttpsLink } from '../../shared/utils/https-link';
import { parseWholeNumber } from '../../shared/utils/whole-number';
import { externalLink, isOpen } from './shop';

/** Text limits of a proposal in characters (PX-03). */
export const MAX_PROPOSAL_NAME = 100;
export const MAX_PROPOSAL_SPEC = 50;
export const MAX_PROPOSAL_NOTE = 500;

/** Whether members can propose now: the switch is on and the group buy is open (PX-02). */
export function canPropose(gb: GroupBuy, now: Date): boolean {
  return !!gb.settings?.proxy?.proposalsOpen && isOpen(gb, now);
}

/** What a proposed product costs on top, in the settings' words; empty without a fee. */
export function proxyFeeSentence(gb: GroupBuy): string {
  const proxy = gb.settings?.proxy;
  if (proxy?.feeKind === ProxyFeeKind.FIXED) {
    return `提出的商品每件另收代購費 ${formatTwd(proxy.feeAmount)}`;
  }
  if (proxy?.feeKind === ProxyFeeKind.PERCENT) {
    return `提出的商品另收商品金額 ${proxy.feePercent}% 的代購費`;
  }
  return '';
}

/** What the caller may still do to their proposals (PX-07): by the group buy's state. */
export type ProposalPhase = 'open' | 'closed' | 'archived';

export function proposalPhase(gb: GroupBuy, now: Date): ProposalPhase {
  if (gb.effectiveStatus === LifecycleStatus.ARCHIVED) return 'archived';
  return isOpen(gb, now) ? 'open' : 'closed';
}

export interface ProposalRow {
  id: string;
  name: string;
  specName: string;
  /** ¥12,800 × 3 */
  price: string;
  link: { href: string; domain: string } | undefined;
  note: string;
  tag: { label: string; tone: UiTagTone };
  rejectReason: string;
  converted: boolean;
  canEdit: boolean;
  canWithdraw: boolean;
  /** Pending on a closed group buy: says why it can only be withdrawn. */
  closedNote: boolean;
}

function tagOf(p: Proposal): ProposalRow['tag'] {
  const label =
    p.status === ProposalStatus.PENDING
      ? '待審核'
      : p.status === ProposalStatus.REJECTED
        ? '已拒絕'
        : p.cancelled
          ? '已取消'
          : '已接受';
  return { label, tone: STATUS_TONES.proposal[label] };
}

export function proposalRow(p: Proposal, phase: ProposalPhase): ProposalRow {
  const pending = p.status === ProposalStatus.PENDING;
  return {
    id: p.id,
    name: p.name,
    specName: p.specName,
    price: `${formatPrice(p.sourceCurrency, p.priceOriginal)} × ${groupDigits(String(p.quantity))}`,
    link: externalLink(p.url),
    note: p.note,
    tag: tagOf(p),
    rejectReason: p.status === ProposalStatus.REJECTED ? p.rejectReason : '',
    converted: p.converted,
    canEdit: pending && phase === 'open',
    canWithdraw: pending && phase !== 'archived',
    closedNote: pending && phase === 'closed',
  };
}

/** What the form holds, as typed. */
export interface ProposalDraft {
  url: string;
  name: string;
  specName: string;
  price: string;
  quantity: string;
  note: string;
}

export type ProposalField = keyof ProposalDraft;

/** What is wrong with each field (PX-03); empty when it is fine. */
export function proposalErrors(d: ProposalDraft): Partial<Record<ProposalField, string>> {
  const out: Partial<Record<ProposalField, string>> = {};
  const length = (v: string) => [...v.trim()].length;
  const url = d.url.trim();
  if (!url) out.url = '請填寫來源連結';
  else if (length(url) > MAX_LINK_CHARS) out.url = `來源連結最多 ${MAX_LINK_CHARS} 字`;
  else if (!isHttpsLink(url)) out.url = HTTPS_LINK_MESSAGE;
  if (!d.name.trim()) out.name = '請填寫名稱';
  else if (length(d.name) > MAX_PROPOSAL_NAME) out.name = `名稱最多 ${MAX_PROPOSAL_NAME} 字`;
  if (length(d.specName) > MAX_PROPOSAL_SPEC) out.specName = `規格最多 ${MAX_PROPOSAL_SPEC} 字`;
  if (!d.price.trim()) out.price = '請填寫原始價格';
  else if (parsePrice(d.price) === null) out.price = '請填數字，最多 2 位小數';
  const quantity = parseWholeNumber(d.quantity);
  if (quantity === null || quantity < 1 || quantity > MAX_ITEM_QUANTITY) {
    out.quantity = `請填 1 到 ${groupDigits(String(MAX_ITEM_QUANTITY))} 的整數`;
  }
  if (length(d.note) > MAX_PROPOSAL_NOTE) out.note = `備註最多 ${MAX_PROPOSAL_NOTE} 字`;
  return out;
}

/** The request's fields: trimmed, the price and quantity read like every typed number. */
export function toProposalInput(d: ProposalDraft) {
  return {
    url: d.url.trim(),
    name: d.name.trim(),
    specName: d.specName.trim(),
    priceOriginal: parsePrice(d.price) ?? '',
    quantity: parseWholeNumber(d.quantity) ?? 0,
    note: d.note.trim(),
  };
}
