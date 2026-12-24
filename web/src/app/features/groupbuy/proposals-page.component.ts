import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';

import type { Proposal } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { pageSubject } from '../../core/layout/page-title';
import { UiButton } from '../../shared/ui/button/button';
import { UiConfirmDialog } from '../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../shared/ui/dialog/dialog.service';
import { UiIcon } from '../../shared/ui/icon/icon';
import { UiMore } from '../../shared/ui/more/more';
import { UiSheet } from '../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError, UiNotFound } from '../../shared/ui/state-card/state-card';
import { UiTag } from '../../shared/ui/tag/tag';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import { isNotFound, loadErrorReason, rpcServerText } from '../../shared/utils/rpc-error';
import { OrderStepComponent } from './order-step';
import { canPropose, proposalPhase, proposalRow } from './proposals';
import { GroupBuyShop } from './shop.store';

/**
 * /g/:id/proposals: what the member proposed here, newest first. A pending
 * one can be edited while the group buy is open and withdrawn until it is
 * archived (PX-07).
 */
@Component({
  selector: 'app-proposals-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    RouterLink,
    OrderStepComponent,
    UiButton,
    UiEmpty,
    UiIcon,
    UiLoadError,
    UiMore,
    UiNotFound,
    UiSheet,
    UiSkeleton,
    UiTag,
  ],
  templateUrl: './proposals-page.component.html',
  styleUrl: './proposals-page.component.css',
})
export class ProposalsPageComponent {
  private readonly route = inject(ActivatedRoute);
  private readonly groupBuys = inject(GroupBuyService);
  private readonly dialogs = inject(UiDialog);
  private readonly toast = inject(UiToastService);
  protected readonly shop = inject(GroupBuyShop);

  protected readonly id = signal('');
  private readonly proposals = signal<readonly Proposal[] | null>(null);
  protected readonly total = signal(0);
  protected readonly failed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  protected readonly loadingMore = signal(false);
  protected readonly moreError = signal('');

  protected readonly ready = computed(
    () => this.proposals() !== null && this.shop.groupBuy()?.id === this.id(),
  );
  protected readonly mayPropose = computed(() => {
    const gb = this.shop.groupBuy();
    return !!gb && canPropose(gb, new Date());
  });
  protected readonly rows = computed(() => {
    const gb = this.shop.groupBuy();
    if (!gb) return [];
    const phase = proposalPhase(gb, new Date());
    return (this.proposals() ?? []).map((p) => proposalRow(p, phase));
  });
  protected readonly hasMore = computed(() => this.rows().length < this.total());
  protected readonly count = computed(() =>
    this.total() > 0 ? `顯示 ${this.rows().length} 筆，共 ${this.total()} 筆。` : '',
  );
  private generation = 0;

  constructor() {
    pageSubject(() => this.shop.groupBuy()?.settings?.title);
    this.route.paramMap.pipe(takeUntilDestroyed()).subscribe((params) => {
      this.id.set(params.get('id') ?? '');
      void this.load();
    });
  }

  protected async load(): Promise<void> {
    const generation = ++this.generation;
    this.proposals.set(null);
    this.failed.set(null);
    this.notFound.set(false);
    this.moreError.set('');
    try {
      const [, page] = await Promise.all([
        this.shop.load(this.id()),
        this.groupBuys.listMyProposals(this.id()),
      ]);
      if (generation !== this.generation) return;
      this.proposals.set(page.proposals);
      this.total.set(page.total);
    } catch (err) {
      if (generation !== this.generation) return;
      // Signed out meanwhile: the error interceptor is already sending them to sign in.
      if (err instanceof ConnectError && err.code === Code.Unauthenticated) return;
      if (isNotFound(err)) this.notFound.set(true);
      else this.failed.set({ reason: loadErrorReason(err) });
    }
  }

  protected async loadMore(): Promise<void> {
    if (this.loadingMore()) return;
    const generation = this.generation;
    const have = this.proposals() ?? [];
    this.loadingMore.set(true);
    this.moreError.set('');
    try {
      const page = await this.groupBuys.listMyProposals(this.id(), have.length);
      if (generation !== this.generation) return;
      // One proposed elsewhere meanwhile shifts the offset: keep each once.
      const seen = new Set(have.map((p) => p.id));
      this.proposals.set([...have, ...page.proposals.filter((p) => !seen.has(p.id))]);
      this.total.set(page.total);
    } catch (err) {
      this.moreError.set(rpcServerText(err, []));
    } finally {
      this.loadingMore.set(false);
    }
  }

  protected withdraw(proposalId: string): void {
    const gb = this.shop.groupBuy();
    if (!gb) return;
    const closed = proposalPhase(gb, new Date()) === 'closed';
    let refused = false;
    this.dialogs
      .open(UiConfirmDialog, {
        data: {
          title: '撤回這一筆？',
          body: closed
            ? '撤回之後這一筆會刪除。團購已截止，撤回後不能再提出。'
            : '撤回之後這一筆會刪除。',
          action: '撤回',
          run: async () => {
            try {
              await this.groupBuys.withdrawMyProposal(proposalId);
            } catch (err) {
              refused = true;
              throw new Error(
                rpcServerText(err, [Code.FailedPrecondition, Code.Aborted], {
                  [Code.NotFound]: '這一筆已經不在了',
                }),
                { cause: err },
              );
            }
          },
        },
      })
      .closed.subscribe((done) => {
        if (done) {
          this.proposals.update((all) => (all ?? []).filter((p) => p.id !== proposalId));
          this.total.update((n) => n - 1);
          this.toast.show('已撤回');
        } else if (refused) {
          // Reviewed or gone meanwhile: show how it stands now.
          void this.load();
        }
      });
  }
}
