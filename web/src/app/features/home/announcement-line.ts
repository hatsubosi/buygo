import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';

import type { Announcement } from '../../core/api/gen/buygo/v1/user_pb';
import { UiChip } from '../../shared/ui/chip/chip';
import { announcementDate } from './announcement-card';

/**
 * The announcements on a phone: one line with the first of them (its title,
 * what it says, and 共 N 則), which opens them all. A pinned one also gets
 * 置頂, its date and two lines of its body. Hidden from 768px, where the home
 * page lists them in a sheet. The text is the user's own: interpolation only.
 */
@Component({
  selector: 'app-announcement-line',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiChip],
  template: `
    <button
      type="button"
      class="line"
      [class.line--pin]="announcement().pinned"
      data-testid="announcement-line"
      (click)="opened.emit()"
    >
      @if (announcement().pinned) {
        <span class="head">
          <ui-chip>置頂</ui-chip>
          <span>{{ date() }}</span>
          <span class="more">共 {{ count() }} 則</span>
        </span>
        <strong>{{ announcement().title }}</strong>
        <span class="body">{{ announcement().body }}</span>
      } @else {
        <span class="text">
          <strong>{{ announcement().title }}</strong>
          <span>{{ announcement().body }}</span>
        </span>
        <span class="more">共 {{ count() }} 則</span>
      }
    </button>
  `,
  styles: `
    :host {
      display: block;
    }
    @media (min-width: 768px) {
      :host {
        display: none;
      }
    }
    .line {
      display: flex;
      align-items: center;
      gap: 10px;
      width: 100%;
      min-height: 52px;
      box-sizing: border-box;
      padding: 8px 14px;
      border: 1px solid var(--line);
      border-radius: var(--radius-card);
      background: var(--surface);
      color: var(--text);
      font: inherit;
      text-align: left;
      cursor: pointer;
    }
    .text {
      flex: 1;
      min-width: 0;
      line-height: 1.4;
    }
    .text > * {
      display: block;
      overflow: hidden;
      white-space: nowrap;
      text-overflow: ellipsis;
    }
    .text span {
      color: var(--text-muted);
      font-size: 13px;
    }
    .more {
      color: var(--accent);
      font-size: 13px;
      font-weight: 700;
      white-space: nowrap;
    }
    /* A pinned one gets its title and two lines of what it says. */
    .line--pin {
      display: block;
      padding: 12px 14px;
      line-height: 1.5;
    }
    .head {
      display: flex;
      align-items: center;
      gap: 8px;
      color: var(--text-muted);
      font-size: 13px;
    }
    .head .more {
      margin-left: auto;
    }
    .line--pin strong,
    .body {
      display: -webkit-box;
      overflow: hidden;
      -webkit-box-orient: vertical;
      -webkit-line-clamp: 2;
      line-clamp: 2;
    }
    .line--pin strong {
      margin-top: 6px;
    }
    .body {
      color: var(--text-muted);
      font-size: 14px;
    }
  `,
})
export class AnnouncementLineComponent {
  /** The first announcement the server sent. */
  readonly announcement = input.required<Announcement>();
  /** How many there are in all. */
  readonly count = input.required<number>();
  readonly opened = output<void>();
  protected readonly date = computed(() => announcementDate(this.announcement()));
}
