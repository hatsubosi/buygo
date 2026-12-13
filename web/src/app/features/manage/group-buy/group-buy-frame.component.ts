import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject } from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterOutlet } from '@angular/router';
import { map } from 'rxjs';
import { ManagerService } from '../../../core/manager/manager.service';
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
  imports: [RouterOutlet, GroupBuyHeaderComponent],
  template: `
    <div class="frame">
      <app-group-buy-header
        [id]="id()"
        [groupBuy]="groupBuy()"
        [missing]="missing()"
        [pendingPayments]="pendingPayments()"
      />
    </div>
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
  protected readonly id = toSignal(
    inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')),
    { initialValue: '' },
  );

  /** The group buy of this URL only: never the previous one while the next loads. */
  protected readonly groupBuy = computed(() => {
    const gb = this.manager.groupBuy();
    return gb && gb.id === this.id() ? gb : null;
  });
  protected readonly pendingPayments = this.manager.pendingPaymentCount;
  /** No such group buy (the tab page says so): only the way back is left. */
  protected readonly missing = computed(() => this.manager.frameFailure() === 'missing');

  constructor() {
    inject(ActivatedRoute)
      .paramMap.pipe(
        map((p) => p.get('id') ?? ''),
        takeUntilDestroyed(),
      )
      .subscribe((id) => void this.manager.openGroupBuy(id));
    inject(DestroyRef).onDestroy(() => this.manager.closeGroupBuy());
  }
}
