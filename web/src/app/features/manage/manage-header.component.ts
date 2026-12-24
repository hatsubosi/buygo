import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { UiPageHeader } from '../../shared/ui/page/page';
import { UiTabs, type UiTabLink } from '../../shared/ui/tabs/tabs';
import { UiTag, type UiTagTone } from '../../shared/ui/tag/tag';

export interface ManageTab {
  path: string;
  label: string;
}

/**
 * Head of every management page of a group buy or an event (shown by the
 * group-buy and event frames): the way back to 我經營的, the name, the status
 * tag with the deadline in a quiet line, then the tabs. The name and status
 * stay blank until they are read, so the way back and the tabs are there
 * while loading; when the thing is not there, only the way back is left.
 */
@Component({
  selector: 'app-manage-header',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiPageHeader, UiTabs, UiTag],
  template: `
    <ui-page-header backLabel="我經營的" backLink="/manage" [heading]="missing() ? null : title()">
      @if (!missing()) {
        <span class="state">
          @if (statusLabel()) {
            <ui-tag [tone]="statusTone()">{{ statusLabel() }}</ui-tag>
          }
          <span>{{ deadline() }}</span>
        </span>
      }
    </ui-page-header>
    @if (!missing()) {
      <ui-tabs [label]="kind() + '管理'" [tabs]="links()" />
    }
  `,
  styles: `
    :host {
      display: block;
    }
    /* Room for the name and the status line before they are read, so the tabs do not jump. */
    :host(:not(.missing)) ui-page-header {
      min-height: 118px;
    }
    /* A management page's status is a quiet line; a member's page says it in bold. */
    .state {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 8px;
      min-height: 24px;
      color: var(--text-muted);
      font-size: 14px;
      font-weight: 400;
    }
    @media (min-width: 900px) {
      :host(:not(.missing)) ui-page-header {
        min-height: 126px;
      }
    }
  `,
  host: { '[class.missing]': 'missing()' },
})
export class ManageHeaderComponent {
  /** 「團購」 or 「活動」: what the tabs are named after (「團購管理」). */
  readonly kind = input.required<string>();
  /** Empty until read. */
  readonly title = input.required<string>();
  /** The thing is not there: only the link back to 我經營的 shows. */
  readonly missing = input(false);
  readonly statusLabel = input.required<string>();
  readonly statusTone = input.required<UiTagTone>();
  /** 「還有 3 天 · 12/18（五）23:59 截止」 and the like. */
  readonly deadline = input.required<string>();
  readonly tabs = input.required<readonly ManageTab[]>();
  /** The URL the tab paths hang under, e.g. /manage/g/<id>. */
  readonly base = input.required<string>();
  /** Pending payment records, shown on the 付款 tab when above 0. */
  readonly pendingPayments = input<number | null>(null);
  /** Proposals waiting for review, shown on the 商品 tab when above 0. */
  readonly pendingProposals = input<number | null>(null);
  /** The tabs as links, with the waiting counts as the notes of 付款 and 商品. */
  protected readonly links = computed<UiTabLink[]>(() => {
    const notes: Record<string, number> = {
      payments: this.pendingPayments() ?? 0,
      products: this.pendingProposals() ?? 0,
    };
    return this.tabs().map((tab) => {
      const count = notes[tab.path] ?? 0;
      return {
        label: tab.label,
        link: [this.base(), tab.path],
        ...(count > 0 ? { note: `${count} ${tab.path === 'payments' ? '待確認' : '待審核'}` } : {}),
      };
    });
  });
}
