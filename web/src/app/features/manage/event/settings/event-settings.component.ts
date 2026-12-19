import { Location } from '@angular/common';
import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
  Injector,
  OnInit,
  signal,
} from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { ReactiveFormsModule, type AbstractControl } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import type { UserRef } from '../../../../core/api/gen/buygo/v1/common_pb';
import type { Event, EventDiscount, EventItem } from '../../../../core/api/gen/buygo/v1/event_pb';
import { ImagePurpose } from '../../../../core/api/gen/buygo/v1/upload_pb';
import { EventService } from '../../../../core/event/event.service';
import { ImageUploadService } from '../../../../core/upload/image-upload.service';
import { ImageError } from '../../../../core/upload/shrink-image';
import { FavoritesService } from '../../../../core/user/favorites.service';
import { UiAlert } from '../../../../shared/ui/alert/alert';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiChoice } from '../../../../shared/ui/choice/choice';
import { UiConfirmDialog, type UiConfirmData } from '../../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';
import { UiIcon } from '../../../../shared/ui/icon/icon';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import { UiLoadError, UiNotFound } from '../../../../shared/ui/state-card/state-card';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { coverColour } from '../../../../shared/utils/cover-colour';
import { loadErrorReason, rpcServerText } from '../../../../shared/utils/rpc-error';
import { toInput, withDeviceZone, zoneLabel } from '../../../../shared/utils/local-time';
import { ManagersSectionComponent } from '../../group-buy/settings/managers-section';
import {
  StatusDialogComponent,
  type StatusDialogData,
} from '../../group-buy/settings/status-dialog';
import { OrganizerContactsBlockComponent } from '../../settings-blocks/organizer-contacts-block';
import { VisibilityBlockComponent } from '../../settings-blocks/visibility-block';
import { PaymentMethodsBlockComponent } from '../../settings-blocks/payment-methods-block';
import {
  STATUS,
  StatusDeadlineBlockComponent,
  statusKey,
  type StatusKey,
} from '../../settings-blocks/status-deadline-block';
import { EventFrameState } from '../event-frame.state';
import {
  discountGroup,
  EVENT_LIMITS,
  eventFieldError,
  eventForm,
  fillEventForm,
  itemGroup,
  type ItemGroup,
  nextLevel,
  revalidateTimes,
  toEventInput,
} from './event-settings-form';
import { zoneOptions } from './time-zone-options';
import { UiBottomBar } from '../../../../shared/ui/bottom-bar/bottom-bar';
import { type HasUnsavedChanges, warnBeforeUnload } from '../../../../shared/utils/unsaved-changes';

/** Server messages written for the organizer (EV-01 to EV-03, field limits). */
const SAY = [Code.FailedPrecondition, Code.InvalidArgument];

/**
 * /manage/e/new and /manage/e/:id/settings. Laid
 * out like the group-buy settings and built from the same blocks: saving
 * sends every setting, item and discount (UpdateEvent replaces them all);
 * status changes, managers and the dangerous actions are separate RPCs
 * that act at once.
 */
@Component({
  selector: 'app-event-settings',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    RouterLink,
    ManagersSectionComponent,
    OrganizerContactsBlockComponent,
    PaymentMethodsBlockComponent,
    StatusDeadlineBlockComponent,
    UiAlert,
    UiBottomBar,
    UiButton,
    UiChoice,
    UiField,
    UiIcon,
    UiInput,
    UiLoadError,
    UiNotFound,
    UiSkeleton,
    VisibilityBlockComponent,
  ],
  templateUrl: './event-settings.component.html',
  styleUrl: './event-settings.component.css',
  host: { '(window:beforeunload)': 'warn($event)' },
})
export class EventSettingsComponent implements OnInit, HasUnsavedChanges {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly events = inject(EventService);
  private readonly frame = inject(EventFrameState, { optional: true });
  private readonly favoritesApi = inject(FavoritesService);
  private readonly uploads = inject(ImageUploadService);
  private readonly dialog = inject(UiDialog);
  private readonly toast = inject(UiToastService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);
  private readonly location = inject(Location);

  /** Null on /manage/e/new. */
  private readonly id = this.route.snapshot.paramMap.get('id');
  protected readonly isNew = this.id === null;
  /** The flat colour of a cover that is missing; the neutral one while the item is new. */
  protected readonly coverBackground = coverColour(this.id);

  protected readonly form = eventForm();
  protected readonly c = this.form.controls;
  protected readonly limits = EVENT_LIMITS;
  protected readonly fieldError = (control: AbstractControl, label: string) =>
    control.touched ? eventFieldError(control, label) : '';

  protected readonly loading = signal(!this.isNew);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  /** The form is on screen: not loading, not failed. */
  protected readonly ready = computed(
    () => !this.loading() && !this.loadFailed() && !this.notFound(),
  );
  protected readonly event = signal<Event | null>(null);
  /** The items as the server has them: a time left as it was is sent back as it was. */
  private readonly storedItems = signal<readonly EventItem[]>([]);
  /** The zone chosen for the start and end times. */
  private readonly zone = toSignal(this.c.timeZone.valueChanges, {
    initialValue: this.c.timeZone.value,
  });
  /** 「日本時間（Asia/Tokyo）」: what the start and end times are in. */
  protected readonly zoneNote = computed(() => zoneLabel(this.zone()));
  protected readonly zones = computed(() => zoneOptions(this.event()?.settings?.timeZone));
  /** 「台北時間。已截止後仍可改回開放中。」: the deadline's zone is always written. */
  protected readonly deadlineHint = () => withDeviceZone('已截止後仍可改回開放中。');
  protected readonly favorites = signal<UserRef[]>([]);
  protected readonly favoritesFailed = signal(false);
  /** /manage/e/new: favourites ticked to become managers after CreateEvent. */
  protected readonly picked = signal<ReadonlySet<string>>(new Set());
  protected readonly saving = signal(false);
  protected readonly saveError = signal('');
  protected readonly coverUrl = signal('');
  protected readonly uploadingCover = signal(false);
  protected readonly coverError = signal('');
  /** The segment shown: the target while its confirm dialog is open. */
  protected readonly shownStatus = signal<StatusKey>('draft');
  /** CreateEvent worked but AddEventManagersFromFavorites did not (shown after the redirect). */
  protected readonly managersFailed = signal(false);

  protected readonly isCreator = computed(() => this.event()?.isCreator ?? false);
  protected readonly currentStatus = computed(() => statusKey(this.event()?.effectiveStatus));

  constructor() {
    // Typed times stay when the zone changes; whether each one is a real time there does not.
    this.c.timeZone.valueChanges.pipe(takeUntilDestroyed()).subscribe(() => {
      revalidateTimes(this.form);
    });
  }

  ngOnInit(): void {
    void this.loadFavorites();
    if (this.isNew) {
      fillEventForm(this.form);
      return;
    }
    const state = this.location.getState() as { managersFailed?: boolean } | null;
    this.managersFailed.set(!!state?.managersFailed);
    void this.load();
  }

  protected async load(): Promise<void> {
    this.loadFailed.set(null);
    this.frame?.reopen(this.id ?? '');
    this.loading.set(true);
    try {
      const res = await this.events.getEvent(this.id ?? '');
      if (!res.event?.canManage) {
        this.notFound.set(true);
        return;
      }
      this.fill(res.event, res.items, res.discounts);
    } catch (err) {
      if (err instanceof ConnectError && err.code === Code.NotFound) this.notFound.set(true);
      else this.loadFailed.set({ reason: loadErrorReason(err) });
    } finally {
      this.loading.set(false);
    }
  }

  /** Managers or invites changed: read the event again, leaving unsaved edits alone. */
  protected async refresh(): Promise<void> {
    try {
      const ev = (await this.events.getEvent(this.id ?? '')).event;
      if (ev?.canManage) this.show(ev);
    } catch {
      // The page keeps what it showed; the next action reports a real problem.
    }
  }

  protected async loadFavorites(): Promise<void> {
    try {
      this.favorites.set(await this.favoritesApi.list());
      this.favoritesFailed.set(false);
    } catch {
      this.favoritesFailed.set(true);
    }
  }

  private fill(ev: Event, items: readonly EventItem[], discounts: readonly EventDiscount[]): void {
    this.show(ev);
    this.storedItems.set(items);
    fillEventForm(this.form, ev, items, discounts);
    this.coverUrl.set(ev.coverImageUrl);
  }

  private show(ev: Event): void {
    this.event.set(ev);
    this.frame?.show(ev);
    this.shownStatus.set(statusKey(ev.effectiveStatus));
  }

  hasUnsavedChanges(): boolean {
    return this.form.dirty || this.picked().size > 0;
  }

  protected warn(event: BeforeUnloadEvent): void {
    warnBeforeUnload(this, event);
  }

  /** Saved, deleted or no longer a manager: leaving loses nothing. */
  protected forgetChanges(): void {
    this.form.markAsPristine();
    this.picked.set(new Set());
  }

  protected togglePicked(id: string, on: boolean): void {
    this.picked.update((set) => {
      const next = new Set(set);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });
  }

  // --- Items and discounts ---

  protected addItem(): void {
    this.c.items.push(itemGroup());
    this.c.items.markAsDirty();
    const last = this.c.items.length - 1;
    afterNextRender(
      () =>
        this.host.nativeElement
          .querySelector<HTMLInputElement>(`[data-testid="item-name-${last}"]`)
          ?.focus(),
      { injector: this.injector },
    );
  }

  protected removeItem(index: number): void {
    this.c.items.removeAt(index);
    this.c.items.markAsDirty();
  }

  protected addDiscount(): void {
    const g = discountGroup();
    g.controls.minItems.setValue(String(nextLevel(this.form)));
    this.c.discounts.push(g);
    this.c.discounts.markAsDirty();
  }

  protected removeDiscount(index: number): void {
    this.c.discounts.removeAt(index);
    this.c.discounts.markAsDirty();
  }

  /** The item's name, or 新項目 while it has none (for the inputs' names). */
  protected itemName(g: ItemGroup): string {
    return g.controls.name.value.trim() || '新項目';
  }

  /** 「入場的價格」. */
  protected itemLabel(g: ItemGroup, what: string): string {
    return `${this.itemName(g)}的${what}`;
  }

  protected capWrong(g: ItemGroup): boolean {
    return g.touched && g.errors?.['capBelowRegistered'] !== undefined;
  }

  protected timesWrong(g: ItemGroup): boolean {
    return g.touched && !!g.errors?.['endBeforeStart'];
  }

  /** The row's own error (times out of order, a cap below the seats taken). */
  protected itemError(g: ItemGroup): string {
    if (!g.touched) return '';
    if (g.errors?.['endBeforeStart']) return '結束時間不能早於開始時間';
    const taken = g.errors?.['capBelowRegistered'];
    if (taken !== undefined) return `已報 ${taken} 個名額，上限不能少於 ${taken}`;
    return '';
  }

  protected levelsError(): string {
    return this.c.discounts.touched && this.c.discounts.errors?.['sameLevel']
      ? '同一個項目數只能有一級優惠'
      : '';
  }

  protected timesError(): string {
    return this.c.endTime.touched && this.form.errors?.['endBeforeStart']
      ? '結束時間不能早於開始時間'
      : '';
  }

  // --- Cover ---

  protected async onCoverPicked(input: HTMLInputElement): Promise<void> {
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    this.coverError.set('');
    this.uploadingCover.set(true);
    try {
      const img = await this.uploads.upload(file, ImagePurpose.COVER);
      this.c.coverImageKey.setValue(img.key);
      this.c.coverImageKey.markAsDirty();
      this.coverUrl.set(img.publicUrl);
    } catch (err) {
      this.coverError.set(
        err instanceof ImageError
          ? err.message
          : rpcServerText(err, [...SAY, Code.ResourceExhausted]),
      );
    } finally {
      this.uploadingCover.set(false);
    }
  }

  protected removeCover(): void {
    this.c.coverImageKey.setValue('');
    this.c.coverImageKey.markAsDirty();
    this.coverUrl.set('');
  }

  // --- Saving ---

  protected async save(): Promise<void> {
    this.saveError.set('');
    this.form.markAllAsTouched();
    if (this.form.invalid) {
      this.focusFirstInvalid();
      return;
    }
    this.saving.set(true);
    try {
      const { settings, items, discounts } = toEventInput(this.form, {
        settings: this.event()?.settings,
        items: this.storedItems(),
      });
      if (this.isNew) {
        const created = await this.events.createEvent(settings, items, discounts);
        const id = created.event?.id ?? '';
        const managersFailed = !(await this.addPicked(id));
        this.forgetChanges();
        this.toast.show('活動已建立');
        await this.router.navigate(['/manage/e', id, 'settings'], {
          state: managersFailed ? { managersFailed: true } : undefined,
        });
        return;
      }
      const updated = await this.events.updateEvent(this.id ?? '', settings, items, discounts);
      if (updated.event) this.fill(updated.event, updated.items, updated.discounts);
      this.toast.show('已儲存');
    } catch (err) {
      // The input stays; the server's reason goes beside 儲存 (EV-02, EV-03).
      this.saveError.set(rpcServerText(err, SAY));
    } finally {
      this.saving.set(false);
    }
  }

  /** True when every ticked favourite became a manager (or none was ticked). */
  private async addPicked(eventId: string): Promise<boolean> {
    const ids = [...this.picked()];
    if (ids.length === 0) return true;
    try {
      await this.events.addManagersFromFavorites(eventId, ids);
      return true;
    } catch {
      return false;
    }
  }

  private focusFirstInvalid(): void {
    afterNextRender(
      () => this.host.nativeElement.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus(),
      { injector: this.injector },
    );
  }

  // --- Status and the dangerous actions ---

  protected askStatus(target: StatusKey | undefined): void {
    const ev = this.event();
    const from = this.currentStatus();
    if (!ev || !target || target === from) return;
    this.shownStatus.set(target);
    const d = ev.settings?.registrationDeadline;
    const deadline = d ? timestampDate(d) : undefined;
    const data: StatusDialogData = {
      ...eventStatusTexts(from, target),
      danger: target === 'archived',
      askDeadline: target === 'open' && from === 'closed' && !!deadline && deadline <= new Date(),
      run: async (reopen) => {
        try {
          const updated = await this.events.updateStatus(ev.id, STATUS[target], reopen);
          this.show(updated);
          if (reopen) {
            const next = updated.settings?.registrationDeadline;
            this.c.deadline.setValue(next ? toInput(timestampDate(next)) : '');
          }
        } catch (err) {
          throw new Error(rpcServerText(err, SAY), { cause: err });
        }
      },
    };
    this.dialog.open(StatusDialogComponent, { data }).closed.subscribe(() => {
      this.shownStatus.set(this.currentStatus());
    });
  }

  protected deleteEvent(): void {
    const ev = this.event();
    if (!ev) return;
    const data: UiConfirmData = {
      title: '刪除這個活動？',
      body: '活動、項目與設定都會刪掉，無法復原。',
      action: '刪除',
      run: async () => {
        try {
          await this.events.deleteEvent(ev.id);
        } catch (err) {
          throw new Error(rpcServerText(err, SAY), { cause: err });
        }
      },
    };
    this.dialog.open(UiConfirmDialog, { data }).closed.subscribe((done) => {
      if (!done) return;
      this.forgetChanges();
      this.toast.show('已刪除');
      void this.router.navigateByUrl('/manage');
    });
  }
}

/** The confirm dialog's words for an event's status change (A-1's table, EV-01). */
export function eventStatusTexts(
  from: StatusKey,
  to: StatusKey,
): Pick<StatusDialogData, 'title' | 'body' | 'action'> {
  switch (to) {
    case 'open':
      return from === 'draft'
        ? {
            title: '改成開放中？',
            body: '成員就看得到這個活動，也可以報名。',
            action: '改成開放中',
          }
        : { title: '重新開放？', body: '成員又可以報名與修改報名。', action: '重新開放' };
    case 'closed':
      return from === 'archived'
        ? { title: '還原成已截止？', body: '成員又看得到這個活動，但不能報名。', action: '還原' }
        : {
            title: '改成已截止？',
            body: '成員不能再報名或修改報名；之後可以改回開放中。',
            action: '改成已截止',
          };
    case 'draft':
      return {
        title: '改回草稿？',
        body: '成員就看不到這個活動。已經有人報名時不能改回草稿。',
        action: '改回草稿',
      };
    case 'archived':
      return {
        title: '封存這個活動？',
        body: '封存後成員看不到這個活動，也不能報名；之後可以還原成已截止。封存 90 天後會清掉帳號後五碼，清掉就找不回來。',
        action: '封存',
      };
  }
}
