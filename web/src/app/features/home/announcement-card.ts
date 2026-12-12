import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { timestampDate } from '@bufbuild/protobuf/wkt';

import type { Announcement } from '../../core/api/gen/buygo/v1/user_pb';
import { UiTag } from '../../shared/ui/tag/tag';
import { formatTaipeiShortDate } from '../../shared/utils/taipei-time';

/**
 * One announcement (canvases Home, HomeDesktop, HomeEmpty): accent left border,
 * 「公告 · M/D」 (the start date in Taipei time), 「置頂」 when pinned, the title and
 * the whole body. Not a link. The text is the user's own: interpolation only,
 * line breaks kept by `white-space: pre-line`, never HTML.
 */
@Component({
  selector: 'app-announcement-card',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiTag],
  host: { style: 'display: block' },
  template: `
    <article class="ann-card">
      <p class="ann-card__meta">
        @if (announcement().pinned) {
          <ui-tag tone="selected">置頂</ui-tag>
        }
        <span>公告 · {{ date() }}</span>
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
      gap: 4px;
      padding: 12px 14px 12px 16px;
      border-left: 3px solid var(--accent);
      border-radius: 4px var(--radius-button) var(--radius-button) 4px;
      background: var(--surface);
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
      font-size: 12px;
    }
    .ann-card__title {
      font-weight: 700;
      line-height: 1.35;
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
  /** The title's heading level: 2 on the page, 4 under the dialog's title. */
  readonly level = input(2);
  protected readonly date = computed(() => {
    const at = this.announcement().startsAt;
    return at ? formatTaipeiShortDate(timestampDate(at), timestampDate(at)) : '';
  });
}
