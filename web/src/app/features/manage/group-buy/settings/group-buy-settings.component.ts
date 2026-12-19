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
import { toSignal } from '@angular/core/rxjs-interop';
import { FormControl, ReactiveFormsModule, type AbstractControl } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { startWith } from 'rxjs';
import type { UserRef } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  type GroupBuy,
  PaymentTiming,
  PickupInfoMode,
  PickupTiming,
  type RateRoundingTemplate,
  RoundingMethod,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ImagePurpose } from '../../../../core/api/gen/buygo/v1/upload_pb';
import { formatPrice, formatTwd } from '../../../../core/groupbuy/money-format';
import { convertPrice, type RoundMode } from '../../../../core/groupbuy/price-convert';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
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
import { toInput, withDeviceZone } from '../../../../shared/utils/local-time';
import { ManagerService } from '../../../../core/manager/manager.service';
import { OrganizerContactsBlockComponent } from '../../settings-blocks/organizer-contacts-block';
import { VisibilityBlockComponent } from '../../settings-blocks/visibility-block';
import { PaymentMethodsBlockComponent } from '../../settings-blocks/payment-methods-block';
import {
  STATUS,
  StatusDeadlineBlockComponent,
  statusKey,
  type StatusKey,
} from '../../settings-blocks/status-deadline-block';
import { ManagersSectionComponent } from './managers-section';
import {
  CURRENCIES,
  fieldError,
  LIMITS,
  PICKUP_TYPES,
  ROUNDING_DIGITS,
  ROUNDING_METHODS,
  resetSettingsForm,
  settingsForm,
  toSettings,
} from './settings-form';
import { StatusDialogComponent, type StatusDialogData } from './status-dialog';
import { TemplateDialogComponent, type TemplateDialogData } from './template-dialog';
import { UiBottomBar } from '../../../../shared/ui/bottom-bar/bottom-bar';
import { type HasUnsavedChanges, warnBeforeUnload } from '../../../../shared/utils/unsaved-changes';

const ROUND_MODES: Partial<Record<RoundingMethod, RoundMode>> = {
  [RoundingMethod.FLOOR]: 'floor',
  [RoundingMethod.CEIL]: 'ceil',
  [RoundingMethod.ROUND]: 'round',
};

/** Server messages written for the organizer (A-1's checks, field limits). */
const SAY = [Code.FailedPrecondition, Code.InvalidArgument];

/**
 * /manage/g/new and /manage/g/:id/settings (the new page
 * reuses its fields plus the favourite-manager ticks). Saving sends every
 * setting (UpdateGroupBuy replaces them all); status changes, managers and
 * the dangerous actions are separate RPCs that act at once.
 */
@Component({
  selector: 'app-group-buy-settings',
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
  templateUrl: './group-buy-settings.component.html',
  styleUrl: './group-buy-settings.component.css',
  host: { '(window:beforeunload)': 'warn($event)' },
})
export class GroupBuySettingsComponent implements OnInit, HasUnsavedChanges {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly groupBuys = inject(GroupBuyService);
  private readonly manager = inject(ManagerService);
  private readonly favoritesApi = inject(FavoritesService);
  private readonly uploads = inject(ImageUploadService);
  private readonly dialog = inject(UiDialog);
  private readonly toast = inject(UiToastService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);
  private readonly location = inject(Location);

  /** Null on /manage/g/new. */
  private readonly id = this.route.snapshot.paramMap.get('id');
  protected readonly isNew = this.id === null;
  /** The flat colour of a cover that is missing; the neutral one while the item is new. */
  protected readonly coverBackground = coverColour(this.id);

  protected readonly form = settingsForm();
  protected readonly c = this.form.controls;
  protected readonly limits = LIMITS;
  /** 「台北時間。已截止後仍可改回開放中。」: the deadline's zone is always written. */
  protected readonly deadlineHint = () => withDeviceZone('已截止後仍可改回開放中。');
  protected readonly pickupTypes = PICKUP_TYPES;
  protected readonly roundingMethods = ROUNDING_METHODS;
  protected readonly roundingDigits = ROUNDING_DIGITS;
  protected readonly RoundingMethod = RoundingMethod;
  protected readonly PickupTiming = PickupTiming;
  protected readonly PaymentTiming = PaymentTiming;
  protected readonly PickupInfoMode = PickupInfoMode;
  protected readonly fieldError = (control: AbstractControl, label: string) =>
    control.touched ? fieldError(control, label) : '';

  protected readonly loading = signal(!this.isNew);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  /** The form is on screen: not loading, not failed. */
  protected readonly ready = computed(
    () => !this.loading() && !this.loadFailed() && !this.notFound(),
  );
  protected readonly groupBuy = signal<GroupBuy | null>(null);
  protected readonly favorites = signal<UserRef[]>([]);
  protected readonly favoritesFailed = signal(false);
  /** /manage/g/new: favourites ticked to become managers after CreateGroupBuy. */
  protected readonly picked = signal<ReadonlySet<string>>(new Set());
  protected readonly saving = signal(false);
  protected readonly saveError = signal('');
  protected readonly coverUrl = signal('');
  protected readonly uploadingCover = signal(false);
  protected readonly coverError = signal('');
  /** The segment shown: the target while its confirm dialog is open. */
  protected readonly shownStatus = signal<StatusKey>('draft');
  /** CreateGroupBuy worked but AddManagersFromFavorites did not (shown after the redirect). */
  protected readonly managersFailed = signal(false);
  /** A currency from the stored settings or a template that the list lacks. */
  private readonly extraCurrency = signal('');

  protected readonly currencies = computed(() => {
    const extra = this.extraCurrency();
    return extra && !CURRENCIES.some((c) => c.code === extra)
      ? [...CURRENCIES, { code: extra, label: extra }]
      : CURRENCIES;
  });
  /** The 試算 amount: not part of the form group, so never saved. */
  protected readonly previewAmount = new FormControl('1000', { nonNullable: true });
  private readonly formValue = toSignal(this.form.valueChanges.pipe(startWith(null)));
  private readonly amountValue = toSignal(
    this.previewAmount.valueChanges.pipe(startWith(this.previewAmount.value)),
    { requireSync: true },
  );
  /** Algorithm A-2 run in the browser; null (shown as nothing) while an input is invalid. */
  protected readonly preview = computed(() => {
    this.formValue();
    const v = this.form.getRawValue();
    const amount = this.amountValue().trim();
    const mode = ROUND_MODES[v.roundingMethod];
    if (!mode) return null;
    const twd = convertPrice(amount, v.exchangeRate.trim(), mode, v.roundingDigit);
    if (twd === null) return null;
    return `${formatPrice(v.sourceCurrency, amount)} → ${formatTwd(twd)}`;
  });
  protected readonly isCreator = computed(() => this.groupBuy()?.isCreator ?? false);
  protected readonly currentStatus = computed(() => statusKey(this.groupBuy()?.effectiveStatus));

  ngOnInit(): void {
    void this.loadFavorites();
    if (this.isNew) return;
    const state = this.location.getState() as { managersFailed?: boolean } | null;
    this.managersFailed.set(!!state?.managersFailed);
    void this.load();
  }

  protected async load(): Promise<void> {
    this.loadFailed.set(null);
    this.manager.reopenFrame(this.id ?? '');
    this.loading.set(true);
    try {
      const gb = (await this.groupBuys.getGroupBuy(this.id ?? '')).groupBuy;
      if (!gb?.canManage) {
        this.notFound.set(true);
        return;
      }
      this.show(gb);
      resetSettingsForm(this.form, gb.settings);
      this.extraCurrency.set(gb.settings?.sourceCurrency ?? '');
      this.coverUrl.set(gb.coverImageUrl);
    } catch (err) {
      if (err instanceof ConnectError && err.code === Code.NotFound) this.notFound.set(true);
      else this.loadFailed.set({ reason: loadErrorReason(err) });
    } finally {
      this.loading.set(false);
    }
  }

  /** Managers or invites changed: read the group buy again, leaving unsaved edits alone. */
  protected async refresh(): Promise<void> {
    try {
      const gb = (await this.groupBuys.getGroupBuy(this.id ?? '')).groupBuy;
      if (gb?.canManage) this.show(gb);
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

  private show(gb: GroupBuy): void {
    this.groupBuy.set(gb);
    this.manager.showGroupBuy(gb);
    this.shownStatus.set(statusKey(gb.effectiveStatus));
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

  protected openTemplates(): void {
    const data: TemplateDialogData = { load: () => this.groupBuys.listRateRoundingTemplates() };
    this.dialog
      .open<TemplateDialogComponent, TemplateDialogData, RateRoundingTemplate>(
        TemplateDialogComponent,
        {
          data,
          size: 'form',
          sheetOnPhone: true,
        },
      )
      .closed.subscribe((t) => {
        if (!t) return;
        this.extraCurrency.set(t.sourceCurrency);
        this.form.patchValue({
          sourceCurrency: t.sourceCurrency,
          exchangeRate: t.exchangeRate,
          roundingMethod: t.rounding?.method || RoundingMethod.CEIL,
          roundingDigit: t.rounding?.digit ?? 0,
        });
        this.form.markAsDirty();
      });
  }

  protected async save(): Promise<void> {
    this.saveError.set('');
    this.form.markAllAsTouched();
    if (this.form.invalid) {
      this.focusFirstInvalid();
      return;
    }
    this.saving.set(true);
    try {
      const settings = toSettings(this.form.getRawValue(), this.groupBuy()?.settings);
      if (this.isNew) {
        const created = await this.groupBuys.createGroupBuy(settings);
        const managersFailed = !(await this.addPicked(created.id));
        this.forgetChanges();
        this.toast.show('團購已建立');
        await this.router.navigate(['/manage/g', created.id, 'settings'], {
          state: managersFailed ? { managersFailed: true } : undefined,
        });
        return;
      }
      const updated = await this.groupBuys.updateGroupBuy(this.id ?? '', settings);
      this.show(updated);
      resetSettingsForm(this.form, updated.settings);
      this.coverUrl.set(updated.coverImageUrl);
      this.toast.show('已儲存');
    } catch (err) {
      // The input stays; the server's reason goes beside 儲存 (GB-20, GB-21, PR-12).
      this.saveError.set(rpcServerText(err, SAY));
    } finally {
      this.saving.set(false);
    }
  }

  /** True when every ticked favourite became a manager (or none was ticked). */
  private async addPicked(groupBuyId: string): Promise<boolean> {
    const ids = [...this.picked()];
    if (ids.length === 0) return true;
    try {
      await this.groupBuys.addManagersFromFavorites(groupBuyId, ids);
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

  protected askStatus(target: StatusKey | undefined): void {
    const gb = this.groupBuy();
    const from = this.currentStatus();
    if (!gb || !target || target === from) return;
    this.shownStatus.set(target);
    const deadline = gb.settings?.deadline ? timestampDate(gb.settings.deadline) : undefined;
    const data: StatusDialogData = {
      ...statusTexts(from, target),
      danger: target === 'archived',
      askDeadline: target === 'open' && from === 'closed' && !!deadline && deadline <= new Date(),
      run: async (reopen) => {
        try {
          const updated = await this.groupBuys.updateStatus(gb.id, STATUS[target], reopen);
          this.show(updated);
          if (reopen) {
            const d = updated.settings?.deadline;
            this.c.deadline.setValue(d ? toInput(timestampDate(d)) : '');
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

  protected deleteGroupBuy(): void {
    const gb = this.groupBuy();
    if (!gb) return;
    const data: UiConfirmData = {
      title: '刪除這個團購？',
      body: '團購、商品與設定都會刪掉，無法復原。',
      action: '刪除',
      run: async () => {
        try {
          await this.groupBuys.deleteGroupBuy(gb.id);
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

/** The confirm dialog's words for a status change (A-1's table). */
export function statusTexts(
  from: StatusKey,
  to: StatusKey,
): Pick<StatusDialogData, 'title' | 'body' | 'action'> {
  switch (to) {
    case 'open':
      return from === 'draft'
        ? {
            title: '改成開放中？',
            body: '成員就看得到這個團購，也可以下單。',
            action: '改成開放中',
          }
        : { title: '重新開放？', body: '成員又可以下單與修改訂單。', action: '重新開放' };
    case 'closed':
      return from === 'archived'
        ? { title: '還原成已截止？', body: '成員又看得到這個團購，但不能下單。', action: '還原' }
        : {
            title: '改成已截止？',
            body: '成員不能再下單或修改訂單；之後可以改回開放中。',
            action: '改成已截止',
          };
    case 'draft':
      return {
        title: '改回草稿？',
        body: '成員就看不到這個團購。已經有人下單時不能改回草稿。',
        action: '改回草稿',
      };
    case 'archived':
      return {
        title: '封存這個團購？',
        body: '封存後成員看不到這個團購，也不能下單；之後可以還原成已截止。封存 90 天後會清掉收件資料與帳號後五碼，清掉就找不回來。',
        action: '封存',
      };
  }
}
