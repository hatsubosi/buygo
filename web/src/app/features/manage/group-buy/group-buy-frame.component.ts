import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  inject,
  signal,
} from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterOutlet } from '@angular/router';
import { map } from 'rxjs';
import { ManagerService } from '../../../core/manager/manager.service';
import { UiSkeleton } from '../../../shared/ui/skeleton/skeleton';
import { GroupBuyHeaderComponent } from './group-buy-header.component';

/**
 * The frame of every group-buy management page (frontend.md「導覽」): the
 * head and the tab bar above the page of the tab. The tab pages read what
 * they need themselves and hand the group buy back with
 * ManagerService.showGroupBuy, so the head follows their saves.
 */
@Component({
  selector: 'app-group-buy-frame',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterOutlet, GroupBuyHeaderComponent, UiSkeleton],
  template: `
    @if (groupBuy(); as gb) {
      <div class="frame">
        <app-group-buy-header [groupBuy]="gb" [pendingPayments]="pendingPayments()" />
      </div>
    } @else if (!failed()) {
      <div class="frame"><ui-skeleton [rows]="1" /></div>
    }
    <router-outlet />
  `,
  styles: `
    .frame {
      box-sizing: border-box;
      max-width: var(--page-max);
      margin: 0 auto 16px;
      padding: 0 var(--page-gutter);
    }
  `,
})
export class GroupBuyFrameComponent {
  private readonly manager = inject(ManagerService);
  private readonly id = toSignal(
    inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')),
    { initialValue: '' },
  );

  /** The group buy of this URL only: never the previous one while the next loads. */
  protected readonly groupBuy = computed(() => {
    const gb = this.manager.groupBuy();
    return gb && gb.id === this.id() ? gb : null;
  });
  protected readonly pendingPayments = this.manager.pendingPaymentCount;
  /** True when opening this URL's group buy failed: no head, no skeleton either. */
  protected readonly failed = signal(false);

  constructor() {
    inject(ActivatedRoute)
      .paramMap.pipe(
        map((p) => p.get('id') ?? ''),
        takeUntilDestroyed(),
      )
      .subscribe((id) => {
        this.failed.set(false);
        this.manager.openGroupBuy(id).catch(() => {
          // The tab page reports what went wrong; the frame just has no head.
          this.failed.set(true);
        });
      });
    inject(DestroyRef).onDestroy(() => this.manager.closeGroupBuy());
  }
}
