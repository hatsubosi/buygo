import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  inject,
  type OnInit,
  signal,
  viewChild,
} from '@angular/core';
import { Code, ConnectError } from '@connectrpc/connect';
import type { Announcement } from '../../../core/api/gen/buygo/v1/user_pb';
import { AdminAnnouncementsService } from '../../../core/user/admin-announcements.service';
import { UiMore } from '../../../shared/ui/more/more';
import { UiPage } from '../../../shared/ui/page/page';
import { UiButton } from '../../../shared/ui/button/button';
import { UiChip } from '../../../shared/ui/chip/chip';
import { UiConfirmDialog } from '../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../shared/ui/dialog/dialog.service';
import { UiSkeleton } from '../../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError } from '../../../shared/ui/state-card/state-card';
import { STATUS_TONES, UiTag } from '../../../shared/ui/tag/tag';
import { UiToastService } from '../../../shared/ui/toast/toast.service';
import { loadErrorReason, rpcErrorText, rpcServerText } from '../../../shared/utils/rpc-error';
import { AdminHeaderComponent } from '../admin-header.component';
import { AnnouncementFormComponent } from './announcement-form';
import { AnnouncementSheetComponent, type AnnouncementSheetData } from './announcement-sheet';
import {
  ANNOUNCEMENT_TICK_MS,
  announcementPeriod,
  type AnnouncementPayload,
  announcementStatus,
} from './announcement-view';

/** Someone else got there first: it is not on the server any more. */
export const GONE_TEXT = '這則公告已經被刪除了，列表已更新';

/** The sentence for a failed save or delete, shown beside the button that was pressed. */
function failureText(err: unknown): string {
  return rpcServerText(err, [Code.InvalidArgument], {
    [Code.PermissionDenied]: '只有系統管理員可以這樣做',
  });
}

function isNotFound(err: unknown): boolean {
  return err instanceof ConnectError && err.code === Code.NotFound;
}

/**
 * /admin/announcements: every announcement in the
 * server's order, with 新增 and 編輯 (press a row) in one form (a side panel on desktop, a
 * bottom sheet below 900px, where there is no room for the panel) and 刪除 inside the form, behind a confirm dialog. The status words
 * are worked out here from the times and the clock.
 */
@Component({
  selector: 'app-admin-announcements',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    AdminHeaderComponent,
    AnnouncementFormComponent,
    UiButton,
    UiChip,
    UiMore,
    UiPage,
    UiSkeleton,
    UiEmpty,
    UiLoadError,
    UiTag,
  ],
  templateUrl: './admin-announcements.component.html',
  styleUrl: './admin-announcements.component.css',
})
export class AdminAnnouncementsComponent implements OnInit {
  private readonly announcements = inject(AdminAnnouncementsService);
  private readonly dialogs = inject(UiDialog);
  private readonly toast = inject(UiToastService);

  protected readonly rows = signal<Announcement[]>([]);
  protected readonly loading = signal(true);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  /** The announcement in the side panel's form; null is a new one. */
  protected readonly editing = signal<Announcement | null>(null);
  /** Phone width: the form is a bottom sheet instead of a panel. */
  protected readonly phone = signal(false);
  protected readonly now = signal(new Date());
  protected readonly views = computed(() =>
    this.rows().map((a) => {
      const status = announcementStatus(a, this.now());
      return {
        a,
        status,
        tone: STATUS_TONES.announcement[status],
        period: announcementPeriod(a, this.now()),
      };
    }),
  );

  private readonly form = viewChild(AnnouncementFormComponent);
  /** Drops the answer of a list request that a newer one has replaced. */
  private generation = 0;

  constructor() {
    const destroyRef = inject(DestroyRef);
    const timer = setInterval(() => this.now.set(new Date()), ANNOUNCEMENT_TICK_MS);
    destroyRef.onDestroy(() => clearInterval(timer));

    if (typeof matchMedia === 'function') {
      const query = matchMedia('(max-width: 899px)');
      this.phone.set(query.matches);
      const onChange = (e: MediaQueryListEvent) => this.phone.set(e.matches);
      query.addEventListener('change', onChange);
      destroyRef.onDestroy(() => query.removeEventListener('change', onChange));
    }
  }

  ngOnInit(): void {
    void this.load();
  }

  protected async load(): Promise<void> {
    const generation = ++this.generation;
    // Reloading keeps the old rows on screen (frontend.md「載入中」).
    this.loadFailed.set(null);
    try {
      const { rows } = await this.announcements.list();
      if (generation !== this.generation) return;
      // Read the clock with the rows: one published a moment ago starts at this minute.
      this.now.set(new Date());
      this.rows.set(rows);
    } catch (err) {
      if (generation !== this.generation) return;
      this.loadFailed.set({ reason: loadErrorReason(err) });
    } finally {
      if (generation === this.generation) this.loading.set(false);
    }
  }

  /** The form's save: create, or update with every field. */
  protected readonly save = async (
    payload: AnnouncementPayload,
    editing: Announcement | null,
  ): Promise<void> => {
    try {
      if (editing) await this.announcements.update(editing.id, payload);
      else await this.announcements.create(payload);
    } catch (err) {
      if (editing && isNotFound(err)) {
        void this.load();
        throw new Error(GONE_TEXT, { cause: err });
      }
      throw new Error(failureText(err), { cause: err });
    }
    this.toast.show(editing ? '已儲存' : '已發佈');
    if (editing && this.editing()?.id === editing.id) this.editing.set(null);
    await this.load();
  };

  protected openCreate(): void {
    this.openSheet(null);
  }

  protected edit(a: Announcement): void {
    if (this.phone()) {
      this.openSheet(a);
      return;
    }
    const form = this.form();
    if (form?.busy()) return;
    if (form?.dirty()) {
      this.confirmDiscard(() => this.startEditing(a));
      return;
    }
    this.startEditing(a);
  }

  /** 取消 in the panel: back to a new announcement. */
  protected stopEditing(): void {
    if (this.form()?.dirty()) this.confirmDiscard(() => this.editing.set(null));
    else this.editing.set(null);
  }

  private remove(a: Announcement): void {
    this.dialogs.open(UiConfirmDialog, {
      data: {
        title: '刪除這則公告？',
        body: '它會從首頁消失，無法復原。',
        action: '刪除',
        run: async () => {
          try {
            await this.announcements.delete(a.id);
          } catch (err) {
            if (isNotFound(err)) {
              this.forget(a.id);
              void this.load();
              throw new Error(GONE_TEXT, { cause: err });
            }
            throw new Error(
              rpcErrorText(err, { [Code.PermissionDenied]: '只有系統管理員可以這樣做' }),
              {
                cause: err,
              },
            );
          }
          this.toast.show('已刪除');
          this.forget(a.id);
          await this.load();
        },
      },
    });
  }

  /** 刪除 in the panel's form: it is the announcement being edited. */
  protected removeEditing(): void {
    const a = this.editing();
    if (a) this.remove(a);
  }

  private openSheet(announcement: Announcement | null): void {
    let removing: Announcement | undefined;
    const data: AnnouncementSheetData = {
      announcement,
      // One dialog at a time: the question comes up once the sheet has closed.
      remove: (a) => (removing = a),
      run: this.save,
    };
    this.dialogs.open(AnnouncementSheetComponent, { sheet: true, data }).closed.subscribe(() => {
      if (removing) this.remove(removing);
    });
  }

  private startEditing(a: Announcement): void {
    this.editing.set(a);
    setTimeout(() => this.form()?.focusTitle());
  }

  /** The announcement is gone: a form editing it goes back to a new one. */
  private forget(id: string): void {
    if (this.editing()?.id === id) this.editing.set(null);
  }

  /** The panel holds typed input: ask before it goes (the dialog never opens over a sheet). */
  private confirmDiscard(proceed: () => void): void {
    const ref = this.dialogs.open(UiConfirmDialog, {
      data: {
        title: '放棄尚未儲存的內容？',
        body: '表單裡改過或輸入的內容會消失。',
        action: '放棄修改',
        run: () => Promise.resolve(),
      },
    });
    ref.closed.subscribe((done) => {
      if (done === true) proceed();
    });
  }
}
