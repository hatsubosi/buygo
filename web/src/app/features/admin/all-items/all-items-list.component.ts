import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  inject,
  input,
  OnInit,
  signal,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { Busy } from '../../../core/layout/busy';
import { UiButton } from '../../../shared/ui/button/button';
import { UiIcon } from '../../../shared/ui/icon/icon';
import { UiReread } from '../../../shared/ui/reread/reread';
import { UiSkeleton } from '../../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError } from '../../../shared/ui/state-card/state-card';
import { UiTag, type UiTagTone } from '../../../shared/ui/tag/tag';
import { loadErrorReason, rpcErrorText } from '../../../shared/utils/rpc-error';

export const PAGE_SIZE = 20;
const SEARCH_DELAY_MS = 300;

/** One line of the list: what the page makes of a GroupBuy or an Event. */
export interface AllItemsRow {
  id: string;
  name: string;
  statusLabel: string;
  statusTone: UiTagTone;
  /** 創建者, or 「—」 when there is none. */
  creator: string;
  /** 訂單數 or 報名數. */
  count: number;
  created: string;
  /** Where the row goes: the item's management. */
  link: string[];
}

export interface AllItemsPage {
  rows: AllItemsRow[];
  total: number;
}

/** Reads one page of the list for a query; the page brings the service call. */
export type AllItemsLoader = (
  query: string,
  limit: number,
  offset: number,
) => Promise<AllItemsPage>;

/**
 * The list behind /admin/group-buys and /admin/events: every item, drafts and
 * archived ones included, with a search by name and 載入更多. A row is the
 * link into that item's management. Below 768px a row is the name, the
 * status and one line (創建者, 訂單數, 建立日期); from there on the same
 * facts stand in columns under a header.
 */
@Component({
  selector: 'app-all-items-list',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiButton, UiIcon, UiReread, UiSkeleton, UiEmpty, UiLoadError, UiTag],
  template: `
    <div class="ui-tools">
      <label class="ui-search">
        <ui-icon name="search" />
        <span class="sr-only">{{ searchName() }}</span>
        <input
          type="search"
          autocomplete="off"
          [attr.placeholder]="placeholder()"
          [value]="rawText()"
          (input)="onSearch($any($event.target).value)"
        />
      </label>
    </div>

    <section [attr.aria-label]="noun() + '列表'">
      @if (loading()) {
        <ui-skeleton [rows]="3" />
      } @else if (loadFailed(); as failed) {
        <ui-load-error [reason]="failed.reason" (retry)="reload()" />
      } @else if (rows().length === 0) {
        @if (filtered()) {
          <ui-empty [message]="'沒有符合條件的' + noun()">
            <button uiButton="primary" type="button" (click)="clearSearch()">清除搜尋</button>
          </ui-empty>
        } @else {
          <ui-empty [message]="'還沒有' + noun()" />
        }
      } @else {
        <div class="list" uiReread>
          <!-- For the eye, from 768px; a row reads its own line (名稱, 狀態, 創建者…) to a screen reader. -->
          <div class="head" aria-hidden="true" data-testid="item-head">
            <span>名稱</span>
            <span>狀態</span>
            <span>創建者</span>
            <span class="num">{{ countLabel() }}</span>
            <span class="num">建立日期</span>
          </div>
          <ul class="rows">
            @for (row of rows(); track row.id) {
              <li>
                <a class="row" [routerLink]="row.link" data-testid="item-row">
                  <b class="name">{{ row.name }}</b>
                  <ui-tag class="status" [tone]="row.statusTone">{{ row.statusLabel }}</ui-tag>
                  <span class="line"
                    >{{ row.creator }}，{{ row.count }} {{ unit() }}，{{ row.created }} 建立</span
                  >
                  <span class="cell" aria-hidden="true">{{ row.creator }}</span>
                  <span class="cell num" aria-hidden="true">{{ row.count }}</span>
                  <span class="cell num" aria-hidden="true">{{ row.created }}</span>
                </a>
              </li>
            }
          </ul>
        </div>
        <p class="count">顯示 {{ rows().length }} 筆，共 {{ total() }} 筆。點一列就進入管理。</p>
        @if (hasMore()) {
          <div class="more">
            <button
              uiButton="secondary"
              type="button"
              [submitting]="loadingMore()"
              [disabled]="refreshing()"
              (click)="loadMore()"
            >
              載入更多
            </button>
          </div>
        }
        @if (moreError()) {
          <p class="error" role="alert">{{ moreError() }}</p>
        }
      }
    </section>
  `,
  styleUrl: './all-items-list.component.css',
})
export class AllItemsListComponent implements OnInit {
  readonly noun = input.required<'團購' | '活動'>();
  readonly countLabel = input.required<'訂單數' | '報名數'>();
  readonly load = input.required<AllItemsLoader>();

  protected readonly searchName = computed(() => '搜尋' + this.noun());
  protected readonly placeholder = computed(() => this.searchName() + '名稱');
  /** 「3 張訂單」「3 筆報名」 */
  protected readonly unit = computed(() => (this.noun() === '團購' ? '張訂單' : '筆報名'));
  /** The search box as typed; the query sent is its trimmed value. */
  protected readonly rawText = signal('');
  protected readonly rows = signal<AllItemsRow[]>([]);
  protected readonly total = signal(0);
  protected readonly loading = signal(true);
  protected readonly loadingMore = signal(false);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly moreError = signal('');
  /** A list request that starts at the first page is running. */
  protected readonly refreshing = signal(false);
  /** The query of the list on screen; paging keeps it, typing does not change it. */
  private readonly appliedQuery = signal('');
  protected readonly filtered = computed(() => this.appliedQuery() !== '');
  protected readonly hasMore = computed(() => this.rows().length < this.total());

  private readonly busy = inject(Busy);
  private searchTimer: ReturnType<typeof setTimeout> | undefined;
  /** Drops the answer of a list request that a newer one has replaced. */
  private generation = 0;

  constructor() {
    inject(DestroyRef).onDestroy(() => clearTimeout(this.searchTimer));
  }

  ngOnInit(): void {
    void this.reload();
  }

  /** Reads the list from the first page; the rows on screen stay until the answer comes. */
  protected async reload(): Promise<void> {
    const generation = ++this.generation;
    const query = this.rawText().trim();
    // Anything but the skeleton is on screen and stays while it is read again.
    const keep = !this.loading();
    this.refreshing.set(true);
    this.loadFailed.set(null);
    this.moreError.set('');
    try {
      const reading = this.load()(query, PAGE_SIZE, 0);
      const page = await (keep ? this.busy.reread(reading) : reading);
      if (generation !== this.generation) return;
      this.appliedQuery.set(query);
      this.rows.set(page.rows);
      this.total.set(page.total);
    } catch (err) {
      if (generation !== this.generation) return;
      this.loadFailed.set({ reason: loadErrorReason(err) });
    } finally {
      if (generation === this.generation) {
        this.loading.set(false);
        this.refreshing.set(false);
      }
    }
  }

  protected async loadMore(): Promise<void> {
    // The offset is the number of rows shown; while the first page is being read again it is stale.
    if (this.refreshing()) return;
    const generation = this.generation;
    const query = this.appliedQuery();
    this.moreError.set('');
    this.loadingMore.set(true);
    try {
      const page = await this.load()(query, PAGE_SIZE, this.rows().length);
      if (generation !== this.generation) return;
      // Never list one item twice, whatever the server's paging did meanwhile.
      this.rows.update((rows) => {
        const shown = new Set(rows.map((r) => r.id));
        return [...rows, ...page.rows.filter((r) => !shown.has(r.id))];
      });
      this.total.set(page.total);
    } catch (err) {
      if (generation === this.generation) this.moreError.set(rpcErrorText(err));
    } finally {
      this.loadingMore.set(false);
    }
  }

  protected onSearch(value: string): void {
    this.rawText.set(value);
    clearTimeout(this.searchTimer);
    this.searchTimer = setTimeout(() => void this.reload(), SEARCH_DELAY_MS);
  }

  protected clearSearch(): void {
    clearTimeout(this.searchTimer);
    this.rawText.set('');
    void this.reload();
  }
}
