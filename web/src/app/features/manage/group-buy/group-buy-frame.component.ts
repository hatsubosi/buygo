import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject } from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import {
  ActivatedRoute,
  type ActivatedRouteSnapshot,
  NavigationEnd,
  Router,
  RouterOutlet,
} from '@angular/router';
import { filter, map, startWith } from 'rxjs';
import { ManagerService } from '../../../core/manager/manager.service';
import { GroupBuyHeaderComponent } from './group-buy-header.component';
import { pageSubject } from '../../../core/layout/page-title';
import { SUB_PAGE_DATA_KEY } from '../sub-page';

/**
 * The frame of every group-buy management page (frontend.md「導覽」): the
 * head and the tab bar above the page of the tab. The tab pages read what
 * they need themselves and hand the group buy back with
 * ManagerService.showGroupBuy, so the head follows their saves.
 */
@Component({
  selector: 'app-group-buy-frame',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterOutlet, GroupBuyHeaderComponent],
  template: `
    <div class="frame" [class.frame--sub]="subPage() && !missing()">
      <app-group-buy-header
        [id]="id()"
        [groupBuy]="groupBuy()"
        [missing]="missing()"
        [pendingPayments]="pendingPayments()"
        [pendingProposals]="pendingProposals()"
      />
    </div>
    <router-outlet />
  `,
  styles: `
    /* The same width and top room as a page (ui-page); the page of the tab follows below. */
    .frame {
      box-sizing: border-box;
      max-width: var(--page-max);
      margin: 0 auto 16px;
      padding: 14px var(--page-gutter) 0;
    }
    @media (min-width: 768px) {
      .frame {
        padding-top: 24px;
      }
    }
    /* Phones: a sub-page shows only its own way back. */
    @media (max-width: 767px) {
      .frame--sub {
        display: none;
      }
    }
  `,
})
export class GroupBuyFrameComponent {
  private readonly manager = inject(ManagerService);
  protected readonly id = toSignal(
    inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')),
    { initialValue: '' },
  );

  private readonly router = inject(Router);
  protected readonly subPage = toSignal(
    this.router.events.pipe(
      filter((e) => e instanceof NavigationEnd),
      startWith(null),
      map(() => !!deepest(this.router.routerState.snapshot.root).data[SUB_PAGE_DATA_KEY]),
    ),
    { requireSync: true },
  );

  /** The group buy of this URL only: never the previous one while the next loads. */
  protected readonly groupBuy = computed(() => {
    const gb = this.manager.groupBuy();
    return gb && gb.id === this.id() ? gb : null;
  });
  protected readonly pendingPayments = this.manager.pendingPaymentCount;
  protected readonly pendingProposals = this.manager.pendingProposalCount;
  /** No such group buy (the tab page says so): only the way back is left. */
  protected readonly missing = computed(() => this.manager.frameFailure() === 'missing');

  constructor() {
    pageSubject(() => this.groupBuy()?.settings?.title);
    inject(ActivatedRoute)
      .paramMap.pipe(
        map((p) => p.get('id') ?? ''),
        takeUntilDestroyed(),
      )
      .subscribe((id) => void this.manager.openGroupBuy(id));
    inject(DestroyRef).onDestroy(() => this.manager.closeGroupBuy());
  }
}

function deepest(route: ActivatedRouteSnapshot): ActivatedRouteSnapshot {
  return route.firstChild ? deepest(route.firstChild) : route;
}
