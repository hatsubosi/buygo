import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, inject } from '@angular/core';

import type { Announcement } from '../../core/api/gen/buygo/v1/user_pb';
import { UiDialogFrame } from '../../shared/ui/dialog/dialog-frame';
import { AnnouncementCardComponent } from './announcement-card';

export interface AnnouncementsDialogData {
  /** In the server's order. */
  announcements: Announcement[];
}

/**
 * 全部公告: every announcement, expanded, in the order the server sent. It has
 * no form and no 取消, so focus starts on the close button; the content scrolls.
 */
@Component({
  selector: 'app-announcements-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiDialogFrame, AnnouncementCardComponent],
  template: `
    <ui-dialog-frame title="全部公告">
      <ul class="list" tabindex="0" aria-label="公告" data-testid="all-announcements-list">
        @for (a of data.announcements; track a.id) {
          <li><app-announcement-card [announcement]="a" [level]="4" /></li>
        }
      </ul>
    </ui-dialog-frame>
  `,
  styles: `
    .list {
      margin: 0;
      padding: 0;
      list-style: none;
    }
    li {
      padding: 12px 0;
    }
    li + li {
      border-top: 1px solid var(--line);
    }
    li:first-child {
      padding-top: 0;
    }
  `,
})
export class AnnouncementsDialogComponent {
  protected readonly data = inject<AnnouncementsDialogData>(DIALOG_DATA);
}
