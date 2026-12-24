import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';

import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import { UiLoadError } from '../../../../shared/ui/state-card/state-card';
import type { ChangeFlow } from './change-flow';

/**
 * The top of a writing dialog: that something changed, who the CONFLICT says
 * owns the bundle now, and the loading and failed states of the read.
 */
@Component({
  selector: 'app-flow-status',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiLoadError, UiSkeleton],
  template: `
    <div role="status" data-testid="flow-notice">
      @if (flow().notice()) {
        <p class="notice">{{ flow().notice() }}</p>
      }
      @for (c of flow().conflicts(); track c.bundleId) {
        @if (c.ownerName) {
          <p>第 {{ numbers().get(c.bundleId) }} 套的主人現在是「{{ c.ownerName }}」</p>
        }
      }
    </div>
    @if (flow().reading()) {
      <ui-skeleton />
    } @else if (flow().readError()) {
      <ui-load-error [reason]="flow().readError()" (retry)="retry.emit()" />
    }
  `,
  styleUrl: './dialog.css',
})
export class FlowStatusComponent {
  readonly flow =
    input.required<Pick<ChangeFlow<unknown>, 'notice' | 'conflicts' | 'reading' | 'readError'>>();
  /** Each bundle's number by its ID. */
  readonly numbers = input.required<ReadonlyMap<string, number>>();
  readonly retry = output<void>();
}
