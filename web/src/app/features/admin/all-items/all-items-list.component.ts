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
import { ConnectError } from '@connectrpc/connect';
import { UiButton } from '../../../shared/ui/button/button';
import { UiIcon } from '../../../shared/ui/icon/icon';
import { UiSkeleton } from '../../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError } from '../../../shared/ui/state-card/state-card';
import { UiTag, type UiTagTone } from '../../../shared/ui/tag/tag';
import { rpcErrorText } from '../../../shared/utils/rpc-error';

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
  /** Where 進入管理 goes. */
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
 * archived ones included, with a search by name, 載入更多 and 進入管理 per row.
 * It is the users page's list (admin-users.component.ts) with the columns and
 * texts of the two nouns. A card per row below 768px (ui-card-table).
 */
@Component({
  selector: 'app-all-items-list',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiButton, UiIcon, UiSkeleton, UiEmpty, UiLoadError, UiTag],
  template: `
    <div class="filters">
      <label class="ui-search search">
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

    <section class="card" [attr.aria-label]="noun() + '列表'">
      @if (loading()) {
        <ui-skeleton [rows]="3" />
      } @else if (loadFailed(); as failed) {
        <ui-load-error [reason]="failed.reason" (retry)="reload()" />
      } @else if (rows().length === 0) {
        @if (filtered()) {
          <ui-empty [message]="'沒有符合條件的' + noun()">
            <button uiButton="secondary" type="button" (click)="clearSearch()">清除搜尋</button>
          </ui-empty>
        } @else {
          <ui-empty [message]="'還沒有' + noun()" />
        }
      } @else {
        <table class="table ui-card-table">
          <thead>
            <tr>
              <th scope="col">名稱</th>
              <th scope="col">狀態</th>
              <th scope="col">創建者</th>
              <th scope="col">{{ countLabel() }}</th>
              <th scope="col">建立日期</th>
              <th scope="col"><span class="sr-only">動作</span></th>
            </tr>
          </thead>
          <tbody>
            @for (row of rows(); track row.id) {
              <tr>
                <th scope="row" class="name">{{ row.name }}</th>
                <td data-label="狀態">
                  <ui-tag [tone]="row.statusTone">{{ row.statusLabel }}</ui-tag>
                </td>
                <td class="creator" data-label="創建者">{{ row.creator }}</td>
                <td class="muted" [attr.data-label]="countLabel()">{{ row.count }}</td>
                <td class="muted" data-label="建立日期">{{ row.created }}</td>
                <td class="actions">
                  <a
                    uiButton="secondary"
                    [routerLink]="row.link"
                    [attr.aria-label]="'進入管理：' + row.name"
                    >進入管理</a
                  >
                </td>
              </tr>
            }
          </tbody>
        </table>
        <div class="foot">
          <span class="count">顯示 {{ rows().length }} 筆，共 {{ total() }} 筆</span>
          @if (hasMore()) {
            <button
              uiButton="secondary"
              type="button"
              [submitting]="loadingMore()"
              [disabled]="refreshing()"
              (click)="loadMore()"
            >
              載入更多
            </button>
          }
        </div>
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
    this.refreshing.set(true);
    this.loadFailed.set(null);
    this.moreError.set('');
    try {
      const page = await this.load()(query, PAGE_SIZE, 0);
      if (generation !== this.generation) return;
      this.appliedQuery.set(query);
      this.rows.set(page.rows);
      this.total.set(page.total);
    } catch (err) {
      if (generation !== this.generation) return;
      this.loadFailed.set({ reason: err instanceof ConnectError ? err.rawMessage : '' });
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
