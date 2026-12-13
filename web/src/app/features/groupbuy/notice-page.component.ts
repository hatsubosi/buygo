import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router } from '@angular/router';

import { OrderDraft } from '../../core/groupbuy/order-draft';
import { UiButton } from '../../shared/ui/button/button';
import { UiChoice } from '../../shared/ui/choice/choice';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiLoadError, UiNotFound } from '../../shared/ui/state-card/state-card';
import { UiTag, type UiTagTone } from '../../shared/ui/tag/tag';
import { formatTaipeiDeadline } from '../../shared/utils/taipei-time';
import { needsNotice } from './checkout';
import { OrderStepComponent } from './order-step';
import { stripView, type StripView } from './shop';
import { GroupBuyShop } from './shop.store';
import { pageSubject } from '../../core/layout/page-title';

/** The same colours as the event page's status tag. */
const STATUS_TAG_TONES: Record<StripView['state'], UiTagTone> = {
  open: 'selected',
  closing: 'warn',
  closed: 'sunken',
};

/**
 * /g/:id/notice (canvas Notice): the organizer's notice and 我已閱讀並同意,
 * only while the group buy has a notice this order has not agreed to (3-10;
 * otherwise straight on to pickup and contact). The agreement goes with
 * SaveMyOrder on the confirm page.
 */
@Component({
  selector: 'app-notice-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [OrderStepComponent, UiButton, UiChoice, UiSkeleton, UiLoadError, UiNotFound, UiTag],
  template: `
    <app-order-step
      title="下單前的注意事項"
      step="notice"
      [withNotice]="true"
      backLabel="選商品"
      [backLink]="'/g/' + id()"
    >
      @if (shop.notFound()) {
        <ui-not-found message="找不到這個團購" />
      } @else if (shop.loadFailed(); as failed) {
        <ui-load-error [reason]="failed.reason" (retry)="load()" />
      } @else if (shop.groupBuy(); as gb) {
        <div class="meta">
          @if (status(); as s) {
            <ui-tag [tone]="s.tone">{{ s.label }}</ui-tag>
          }
          <span>{{ organizer() }}</span>
        </div>
        <section class="card">
          <h2>下單前請先看注意事項</h2>
          <p class="text">{{ gb.settings?.noticeText }}</p>
        </section>
        <ui-choice [boxed]="true">
          <input type="checkbox" [checked]="agreed()" (change)="toggle($event)" />
          我已閱讀並同意以上注意事項
        </ui-choice>
      } @else {
        <ui-skeleton [rows]="2" />
      }
      <div stepFooter>
        <button
          uiButton="primary"
          size="page"
          type="button"
          class="go"
          [disabled]="!agreed() || !shop.groupBuy()"
          (click)="next()"
        >
          同意並繼續
        </button>
      </div>
    </app-order-step>
  `,
  styles: `
    .card {
      display: flex;
      flex-direction: column;
      gap: 10px;
      padding: 14px;
      border-radius: var(--radius-card);
      background: var(--surface);
    }
    .meta {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 6px 8px;
      padding: 0 4px;
      color: var(--text-muted);
      font-size: 13px;
    }
    h2 {
      margin: 0;
      font-size: 16px;
      font-weight: 700;
    }
    .text {
      margin: 0;
      color: var(--text);
      font-size: 14px;
      line-height: 1.7;
      white-space: pre-line;
      overflow-wrap: anywhere;
    }
    .go {
      width: 100%;
    }
  `,
})
export class NoticePageComponent {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  protected readonly shop = inject(GroupBuyShop);
  private readonly draft = inject(OrderDraft);

  protected readonly id = signal('');
  protected readonly agreed = this.draft.noticeAgreed;

  /** 開放中 · 還有 15 天 */
  protected readonly status = computed(() => {
    const gb = this.shop.groupBuy();
    if (!gb) return null;
    const v = stripView(gb, new Date());
    return { label: `${v.label} · ${v.headline}`, tone: STATUS_TAG_TONES[v.state] };
  });
  /** 小安 主辦 · 11/30（一）23:59 截止 */
  protected readonly organizer = computed(() => {
    const gb = this.shop.groupBuy();
    const name = gb?.creator?.displayName;
    const deadline = gb?.settings?.deadline;
    const parts = name ? [`${name} 主辦`] : [];
    if (deadline) {
      const d = new Date(Number(deadline.seconds) * 1000);
      parts.push(`${formatTaipeiDeadline(d, new Date())} 截止`);
    }
    return parts.join(' · ');
  });

  constructor() {
    pageSubject(() => this.shop.groupBuy()?.settings?.title);
    this.route.paramMap.pipe(takeUntilDestroyed()).subscribe((params) => {
      this.id.set(params.get('id') ?? '');
      this.draft.use(this.id());
      this.load();
    });
    // Nothing to agree to (no notice, or this order already agreed): go on.
    effect(() => {
      const gb = this.shop.groupBuy();
      if (gb && gb.id === this.id() && !needsNotice(gb, this.shop.order())) {
        void this.router.navigate(['/g', this.id(), 'checkout'], { replaceUrl: true });
      }
    });
  }

  protected load(): void {
    void this.shop.load(this.id());
  }

  protected toggle(event: Event): void {
    this.draft.setNoticeAgreed((event.target as HTMLInputElement).checked);
  }

  protected next(): void {
    if (this.agreed()) void this.router.navigate(['/g', this.id(), 'checkout']);
  }
}
