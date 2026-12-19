import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { timestampDate } from '@bufbuild/protobuf/wkt';

import type { Announcement } from '../../core/api/gen/buygo/v1/user_pb';
import { UiChip } from '../../shared/ui/chip/chip';
import { formatShortDate } from '../../shared/utils/local-time';

/** M/D of the day an announcement starts showing, in the device's zone; '' without one. */
export function announcementDate(a: Announcement): string {
  const at = a.startsAt;
  return at ? formatShortDate(timestampDate(at), timestampDate(at)) : '';
}

/**
 * One announcement: its date (the start date in the device's zone) with
 * 「置頂」 when pinned, the title and the whole body. Not a link. The text is
 * the user's own: interpolation only, line breaks kept by
 * `white-space: pre-line`, never HTML.
 */
@Component({
  selector: 'app-announcement-card',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiChip],
  host: { style: 'display: block' },
  template: `
    <article class="ann-card">
      <p class="ann-card__meta">
        @if (announcement().pinned) {
          <ui-chip>置頂</ui-chip>
        }
        <span>{{ date() }}</span>
      </p>
      <p class="ann-card__title" role="heading" [attr.aria-level]="level()">
        {{ announcement().title }}
      </p>
      @if (announcement().body) {
        <p class="ann-card__body">{{ announcement().body }}</p>
      }
    </article>
  `,
  styles: `
    .ann-card {
      display: flex;
      flex-direction: column;
      gap: 2px;
      color: var(--text);
      overflow-wrap: anywhere;
    }
    p {
      margin: 0;
    }
    .ann-card__meta {
      display: flex;
      align-items: center;
      gap: 8px;
      color: var(--text-muted);
      font-size: 13px;
    }
    .ann-card__title {
      font-weight: 700;
      line-height: 1.4;
    }
    .ann-card__body {
      color: var(--text-muted);
      font-size: 14px;
      white-space: pre-line;
    }
  `,
})
export class AnnouncementCardComponent {
  readonly announcement = input.required<Announcement>();
  /** The title's heading level: 3 on the page, 4 under the dialog's title. */
  readonly level = input(3);
  protected readonly date = computed(() => announcementDate(this.announcement()));
}
