import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { UiEmpty } from '../../shared/ui/state-card/state-card';

/**
 * Placeholder for pages removed in work item 2-0 and rebuilt later: ordering
 * in stage 3, the manager's orders and fulfillment in stage 4. The route's
 * data.message says which.
 */
@Component({
  selector: 'app-rebuilding',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiEmpty, RouterLink],
  template: `
    <div class="page">
      <ui-empty [message]="message()">
        <a class="home" routerLink="/">回首頁</a>
      </ui-empty>
    </div>
  `,
  styles: `
    .page {
      max-width: 640px;
      margin: 0 auto;
      padding: 24px 16px;
    }
    a.home {
      display: flex;
      align-items: center;
      min-height: 44px;
      color: var(--accent);
      text-decoration: none;
    }
    a.home:hover {
      color: var(--accent-hover);
    }
  `,
})
export class RebuildingComponent {
  /** Bound from the route's data by withComponentInputBinding. */
  readonly message = input('這個功能重做中');
}
