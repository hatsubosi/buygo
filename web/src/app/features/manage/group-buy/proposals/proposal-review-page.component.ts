import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  OnInit,
  signal,
} from '@angular/core';
import { ActivatedRoute } from '@angular/router';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { LifecycleStatus } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  type GroupBuy,
  type Proposal,
  ProposalStatus,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ImagePurpose } from '../../../../core/api/gen/buygo/v1/upload_pb';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { formatPrice, formatTwd, groupDigits } from '../../../../core/groupbuy/money-format';
import { orderErrorDetail } from '../../../../core/groupbuy/order-error';
import { avatarInitial } from '../../../../core/layout/shell/nav-items';
import { ManagerService } from '../../../../core/manager/manager.service';
import { ImageUploadService } from '../../../../core/upload/image-upload.service';
import { ImageError } from '../../../../core/upload/shrink-image';
import { UiAlert } from '../../../../shared/ui/alert/alert';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiIcon } from '../../../../shared/ui/icon/icon';
import { UiMore } from '../../../../shared/ui/more/more';
import { UiPage, UiPageHeader } from '../../../../shared/ui/page/page';
import { UiSegmented, type UiSegment } from '../../../../shared/ui/segmented/segmented';
import { UiSheet } from '../../../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError, UiNotFound } from '../../../../shared/ui/state-card/state-card';
import { STATUS_TONES, UiTag, type UiTagTone } from '../../../../shared/ui/tag/tag';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { formatDateTime } from '../../../../shared/utils/local-time';
import { loadErrorReason, rpcServerText } from '../../../../shared/utils/rpc-error';
import { externalLink } from '../../../groupbuy/shop';
import { groupBuyIdOf } from '../progress/group-buy-id';
import {
  AcceptProposalDialog,
  type AcceptProposalData,
  type AcceptResult,
} from './accept-proposal-dialog';
import {
  RejectProposalDialog,
  type RejectProposalData,
  type RejectResult,
} from './reject-proposal-dialog';
import { pricerOf, unitOf } from '../../../../core/groupbuy/proposal-price';
import { acceptPreview } from './review-view';

export const CONFLICT_TEXT = '成員剛改過這一筆，請看過新的內容再決定';

/** Server messages written for the organizer. */
const SAY = [Code.FailedPrecondition, Code.InvalidArgument, Code.ResourceExhausted];

type View = 'pending' | 'decided';

interface ReviewRow {
  proposal: Proposal;
  who: string;
  avatar: string;
  initial: string;
  /** ¥12,800 × 3 */
  price: string;
  /** The same piece in NT$. */
  twd: string;
  link: { href: string; domain: string } | undefined;
  /** When it was proposed, or decided. */
  at: string;
  tag: { label: string; tone: UiTagTone };
}

/**
 * /manage/g/:id/products/proposals: what members proposed, the waiting ones
 * (oldest first) and the decided ones. 接受 and 拒絕 carry the version on
 * screen, so a proposal edited meanwhile is read again instead (PX-09).
 */
@Component({
  selector: 'app-proposal-review-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    UiAlert,
    UiButton,
    UiEmpty,
    UiIcon,
    UiLoadError,
    UiMore,
    UiNotFound,
    UiPage,
    UiPageHeader,
    UiSegmented,
    UiSheet,
    UiSkeleton,
    UiTag,
  ],
  templateUrl: './proposal-review-page.component.html',
  styleUrl: './proposal-review-page.component.css',
})
export class ProposalReviewPageComponent implements OnInit {
  private readonly groupBuys = inject(GroupBuyService);
  private readonly manager = inject(ManagerService);
  private readonly uploads = inject(ImageUploadService);
  private readonly dialog = inject(UiDialog);
  private readonly toast = inject(UiToastService);

  protected readonly conflictText = CONFLICT_TEXT;
  protected readonly id = groupBuyIdOf(inject(ActivatedRoute));

  protected readonly loading = signal(true);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  private readonly groupBuy = signal<GroupBuy | null>(null);
  private readonly vips = signal<ReadonlySet<string>>(new Set());

  protected readonly view = signal<View>('pending');
  protected readonly views: UiSegment<View>[] = [
    { value: 'pending', label: '待審核' },
    { value: 'decided', label: '已處理' },
  ];
  private readonly pending = signal<readonly Proposal[]>([]);
  protected readonly pendingCount = signal(0);
  /** Null until 已處理 is opened. */
  private readonly decided = signal<readonly Proposal[] | null>(null);
  private readonly decidedTotal = signal(0);
  protected readonly decidedFailed = signal<{ reason: string } | null>(null);
  protected readonly loadingMore = signal(false);
  protected readonly moreError = signal('');
  protected readonly conflict = signal(false);

  /** Proposals are reviewed while open or closed only (PX-08). */
  protected readonly reviewable = computed(() => {
    const status = this.groupBuy()?.effectiveStatus;
    return status === LifecycleStatus.OPEN || status === LifecycleStatus.CLOSED;
  });
  protected readonly waiting = computed(() => this.rows(this.pending()));
  protected readonly done = computed(() => {
    const list = this.decided();
    return list === null ? null : this.rows(list);
  });
  protected readonly shown = computed(() =>
    this.view() === 'pending' ? this.waiting() : this.done(),
  );
  protected readonly total = computed(() =>
    this.view() === 'pending' ? this.pendingCount() : this.decidedTotal(),
  );
  protected readonly hasMore = computed(() => (this.shown()?.length ?? 0) < this.total());
  protected readonly count = computed(() =>
    this.total() > 0 ? `顯示 ${this.shown()?.length ?? 0} 筆，共 ${this.total()} 筆。` : '',
  );
  private generation = 0;

  ngOnInit(): void {
    void this.load();
  }

  protected async load(): Promise<void> {
    this.loadFailed.set(null);
    this.manager.reopenFrame(this.id);
    this.loading.set(true);
    try {
      const gb = (await this.groupBuys.getGroupBuy(this.id)).groupBuy;
      if (!gb?.canManage) {
        this.notFound.set(true);
        return;
      }
      const vips = gb.vipExchangeRate ? await this.groupBuys.listVips(this.id) : [];
      this.vips.set(new Set(vips.map((u) => u.id)));
      this.groupBuy.set(gb);
      this.manager.showGroupBuy(gb);
      await this.read();
    } catch (err) {
      if (err instanceof ConnectError && err.code === Code.NotFound) this.notFound.set(true);
      else this.loadFailed.set({ reason: loadErrorReason(err) });
    } finally {
      this.loading.set(false);
    }
  }

  /** The waiting ones from the start; 已處理 is read again when it is on screen. */
  private async read(): Promise<void> {
    const generation = ++this.generation;
    const res = await this.groupBuys.listProposals(this.id, ProposalStatus.PENDING);
    if (generation !== this.generation) return;
    this.pending.set(res.proposals);
    this.pendingCount.set(res.pendingCount);
    this.decided.set(null);
    this.moreError.set('');
    if (this.view() === 'decided') await this.readDecided();
  }

  protected pick(view: View | undefined): void {
    if (!view) return;
    this.view.set(view);
    this.moreError.set('');
    if (view === 'decided' && this.decided() === null) void this.readDecided();
  }

  /**
   * The list of all proposals has the waiting ones first, so the decided ones
   * start after them.
   */
  private async decidedPage(offset: number) {
    const res = await this.groupBuys.listProposals(
      this.id,
      ProposalStatus.UNSPECIFIED,
      this.pendingCount() + offset,
    );
    return {
      proposals: res.proposals.filter((p) => p.status !== ProposalStatus.PENDING),
      total: res.total - res.pendingCount,
      pendingCount: res.pendingCount,
    };
  }

  protected async readDecided(): Promise<void> {
    const generation = this.generation;
    this.decidedFailed.set(null);
    try {
      let page = await this.decidedPage(0);
      // One proposed or withdrawn meanwhile moves where the decided ones start.
      if (page.pendingCount !== this.pendingCount()) {
        this.pendingCount.set(page.pendingCount);
        page = await this.decidedPage(0);
      }
      if (generation !== this.generation) return;
      this.decided.set(page.proposals);
      this.decidedTotal.set(page.total);
    } catch (err) {
      if (generation === this.generation) this.decidedFailed.set({ reason: loadErrorReason(err) });
    }
  }

  protected async loadMore(): Promise<void> {
    if (this.loadingMore()) return;
    const generation = this.generation;
    const view = this.view();
    const have = (view === 'pending' ? this.pending() : this.decided()) ?? [];
    this.loadingMore.set(true);
    this.moreError.set('');
    try {
      const page =
        view === 'pending'
          ? await this.groupBuys.listProposals(this.id, ProposalStatus.PENDING, have.length)
          : await this.decidedPage(have.length);
      if (generation !== this.generation) return;
      const seen = new Set(have.map((p) => p.id));
      const all = [...have, ...page.proposals.filter((p) => !seen.has(p.id))];
      if (view === 'pending') {
        this.pending.set(all);
        this.pendingCount.set(page.pendingCount);
      } else {
        this.decided.set(all);
        this.decidedTotal.set(page.total);
      }
    } catch (err) {
      this.moreError.set(rpcServerText(err, []));
    } finally {
      this.loadingMore.set(false);
    }
  }

  private rows(list: readonly Proposal[]): ReviewRow[] {
    const gb = this.groupBuy();
    if (!gb) return [];
    const pricer = pricerOf(gb);
    return list.map((p) => {
      const who = p.proposer?.displayName ?? '';
      const one = unitOf(pricer, p.priceOriginal, this.vips().has(p.proposer?.id ?? ''));
      const at = p.decidedAt ?? p.createdAt;
      const label =
        p.status === ProposalStatus.PENDING
          ? '待審核'
          : p.status === ProposalStatus.REJECTED
            ? '已拒絕'
            : p.cancelled
              ? '已取消'
              : '已接受';
      const pending = p.status === ProposalStatus.PENDING;
      const typed = `${formatPrice(p.sourceCurrency, p.priceOriginal)} × ${groupDigits(String(p.quantity))}`;
      return {
        proposal: p,
        who,
        avatar: p.proposer?.avatarUrl ?? '',
        initial: avatarInitial(who),
        // A proposal keeps what the member typed, not what was accepted
        // (PX-11): once decided, say so and convert nothing.
        price: pending ? typed : `提出時：${typed}`,
        twd: pending && one ? `${pricer.wholeOrder ? '約' : '單價'} ${formatTwd(one.unit)}` : '',
        link: externalLink(p.url),
        at: at ? formatDateTime(timestampDate(at)) : '',
        tag: { label, tone: STATUS_TONES.proposal[label] },
      };
    });
  }

  protected accept(proposal: Proposal): void {
    const gb = this.groupBuy();
    if (!gb) return;
    this.conflict.set(false);
    const pricer = pricerOf(gb);
    const vip = this.vips().has(proposal.proposer?.id ?? '');
    const data: AcceptProposalData = {
      proposal,
      currency: pricer.currency,
      preview: (price, quantity) => acceptPreview(pricer, price, quantity, vip),
      upload: (file) => this.upload(file),
      run: (accepted) =>
        this.decide(() =>
          this.groupBuys.acceptProposal({
            proposalId: proposal.id,
            expectedVersion: proposal.version,
            ...accepted,
          }),
        ),
    };
    this.dialog
      .open<AcceptProposalDialog, AcceptProposalData, AcceptResult>(AcceptProposalDialog, {
        data,
        size: 'form',
        fullOnPhone: true,
      })
      .closed.subscribe((result) => this.after(result, '已接受'));
  }

  protected reject(proposal: Proposal): void {
    this.conflict.set(false);
    const data: RejectProposalData = {
      name: proposal.name,
      run: (reason) =>
        this.decide(() => this.groupBuys.rejectProposal(proposal.id, proposal.version, reason)),
    };
    this.dialog
      .open<RejectProposalDialog, RejectProposalData, RejectResult>(RejectProposalDialog, {
        data,
        sheetOnPhone: true,
      })
      .closed.subscribe((result) => this.after(result, '已拒絕'));
  }

  /** False on CONFLICT: nothing was written, and the member's new words are to be read. */
  private async decide(work: () => Promise<void>): Promise<boolean> {
    try {
      await work();
      return true;
    } catch (err) {
      if (orderErrorDetail(err)?.reason === 'CONFLICT') return false;
      throw new Error(rpcServerText(err, SAY, { [Code.NotFound]: '這一筆已經不在了' }), {
        cause: err,
      });
    }
  }

  /** `result` is undefined when the dialog was closed without deciding. */
  private after(result: AcceptResult | RejectResult | undefined, done: string): void {
    if (result === 'conflict') this.conflict.set(true);
    else if (result) this.toast.show(done);
    // Also after closing without deciding: a refusal in the dialog may have
    // said that the list is out of date.
    void this.reread();
  }

  private async reread(): Promise<void> {
    try {
      await Promise.all([this.read(), this.manager.refreshPendingProposals(this.id)]);
    } catch {
      // The list stays as it was; the next action reports a real problem.
    }
  }

  private async upload(file: File) {
    try {
      return await this.uploads.upload(file, ImagePurpose.PRODUCT);
    } catch (err) {
      const text = err instanceof ImageError ? err.message : rpcServerText(err, SAY);
      throw new Error(text, { cause: err });
    }
  }
}
