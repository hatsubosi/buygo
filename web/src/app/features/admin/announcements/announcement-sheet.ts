import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import type { Announcement } from '../../../core/api/gen/buygo/v1/user_pb';
import { UiDialogFrame } from '../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../shared/ui/dialog/dialog.service';
import { AnnouncementFormComponent } from './announcement-form';
import type { AnnouncementPayload } from './announcement-view';

export interface AnnouncementSheetData {
  /** Unset adds an announcement; set edits it. */
  announcement: Announcement | null;
  /** 刪除 in the form: the sheet closes first, the page then asks (one dialog at a time). */
  remove?: (announcement: Announcement) => void;
  /** Rejects with an Error whose message is the sentence to show. */
  run: (payload: AnnouncementPayload, editing: Announcement | null) => Promise<void>;
}

/** The announcement form in a bottom sheet (phones); closes with `true` once saved. */
@Component({
  selector: 'app-announcement-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiDialogFrame, AnnouncementFormComponent],
  template: `
    <ui-dialog-frame [title]="data.announcement ? '編輯公告' : '新增公告'">
      <app-announcement-form
        [announcement]="data.announcement"
        [run]="data.run"
        [heading]="false"
        (saved)="ref.close(true)"
        (cancelled)="ref.requestClose()"
        (removed)="remove()"
      />
    </ui-dialog-frame>
  `,
})
export class AnnouncementSheetComponent {
  protected readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<AnnouncementSheetData>(DIALOG_DATA);

  protected remove(): void {
    const a = this.data.announcement;
    if (!a) return;
    this.data.remove?.(a);
    this.ref.close();
  }
}
