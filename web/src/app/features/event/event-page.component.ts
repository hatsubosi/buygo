import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  computed,
  inject,
  signal,
} from '@angular/core';
import { DOCUMENT } from '@angular/common';
import { create } from '@bufbuild/protobuf';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';

import {
  ContactPlatform,
  ContactSchema,
  LifecycleStatus,
} from '../../core/api/gen/buygo/v1/common_pb';
import { RegistrationItemInputSchema } from '../../core/api/gen/buygo/v1/event_pb';
import { AuthService } from '../../core/auth/auth.service';
import { EventService } from '../../core/event/event.service';
import { registrationErrorMessage } from '../../core/event/registration-error';
import { formatTwd } from '../../core/groupbuy/money-format';
import { orderErrorDetail } from '../../core/groupbuy/order-error';
import { UiBottomBar } from '../../shared/ui/bottom-bar/bottom-bar';
import { UiButton } from '../../shared/ui/button/button';
import { UiChoice } from '../../shared/ui/choice/choice';
import { UiConfirmDialog } from '../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../shared/ui/field/field';
import { UiIcon } from '../../shared/ui/icon/icon';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiLoadError, UiNotFound } from '../../shared/ui/state-card/state-card';
import { UiTag } from '../../shared/ui/tag/tag';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import {
  CONTACT_PLATFORMS,
  contactErrors,
  platformLabel,
  type ContactField,
} from '../groupbuy/checkout';
import { paymentRows } from '../groupbuy/my-order';
import { isPublic, OrganizerContactsComponent } from '../groupbuy/organizer-contacts';
import { acceptedMethods } from '../groupbuy/payment-form';
import { CLOCK_TICK_MS } from '../groupbuy/shop-page.component';
import {
  discountHint,
  estimate,
  eventMeta,
  eventTime,
  isOpen,
  itemLine,
  lockedNote,
  needsNotice,
  registeredCard,
  sameSeats,
  savedSeats,
  startContact,
  statusTag,
} from './event-page';
import { CheckinQrDialogComponent, checkinQrData } from './checkin-qr/checkin-qr-dialog';
import { ItemsPickerComponent } from './items-picker';
import { EventPageStore } from './event.store';
import { pageSubject } from '../../core/layout/page-title';
import { PageArrival } from '../../core/layout/page-arrival';

/** What the page lets the member do (5-7's three looks, plus closed to newcomers). */
export type EventPageMode = 'new' | 'edit' | 'locked' | 'closed';

const CONTACT_ORDER: ContactField[] = ['platform', 'handle', 'note'];

/**
 * /e/:id (canvases EventDetail, EventDetailLocked): the event, its items with
 * price and seats left, the seats chosen (a stepper, or a checkbox for an item
 * with one seat each), the multi-item discount, the contact and the notice on
 * one page. Someone registered sees what they registered for; 修改報名 turns
 * the page into the form, and 取消報名 shows as the registration allows.
 */
@Component({
  selector: 'app-event-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    RouterLink,
    UiBottomBar,
    UiButton,
    UiChoice,
    UiField,
    UiIcon,
    UiInput,
    UiSkeleton,
    UiLoadError,
    UiNotFound,
    ItemsPickerComponent,
    OrganizerContactsComponent,
    UiTag,
  ],
  templateUrl: './event-page.component.html',
  styleUrl: './event-page.component.css',
})
export class EventPageComponent {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly auth = inject(AuthService);
  private readonly events = inject(EventService);
  private readonly dialogs = inject(UiDialog);
  private readonly toast = inject(UiToastService);
  private readonly arrival = inject(PageArrival);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly origin = inject(DOCUMENT).location.origin;
  protected readonly store = inject(EventPageStore);

  protected readonly id = signal('');
  protected readonly now = signal(new Date());
  protected readonly ready = signal(false);
  protected readonly seats = signal<ReadonlyMap<string, number>>(new Map());
  protected readonly agreed = signal(false);
  protected readonly sending = signal(false);
  protected readonly failure = signal('');
  protected readonly platforms = CONTACT_PLATFORMS;

  protected readonly ev = this.store.event;
  protected readonly reg = this.store.registration;
  protected readonly signedIn = this.auth.isAuthenticated;
  /**
   * The organizer contacts for this viewer: those set to everyone, or any
   * when the viewer has registered. A manager who has not registered is sent
   * the participants-only ones too, but is not one of the participants.
   */
  protected readonly contacts = computed(() => {
    const contacts = this.ev()?.settings?.organizerContacts;
    return isPublic(contacts) || !!this.reg() ? contacts : undefined;
  });

  protected readonly form = new FormGroup({
    platform: new FormControl<ContactPlatform>(ContactPlatform.UNSPECIFIED, { nonNullable: true }),
    handle: new FormControl('', { nonNullable: true }),
    note: new FormControl('', { nonNullable: true }),
  });
  private readonly contactValue = toSignal(this.form.valueChanges, {
    initialValue: this.form.getRawValue(),
  });
  private readonly contact = computed(() => ({
    ...this.form.getRawValue(),
    ...this.contactValue(),
  }));
  private readonly touched = signal<ReadonlySet<ContactField>>(new Set());
  private readonly submitted = signal(false);
  private readonly contactErrs = computed(() => contactErrors(this.contact()));

  protected readonly open = computed(() => {
    const ev = this.ev();
    return !!ev && isOpen(ev, this.now());
  });
  protected readonly mode = computed<EventPageMode>(() => {
    const r = this.reg();
    if (r) return r.canModify ? 'edit' : 'locked';
    return this.open() ? 'new' : 'closed';
  });
  /** 修改報名 was pressed: the form instead of the registration. */
  private readonly changing = signal(false);
  protected readonly revising = computed(() => this.mode() === 'edit' && this.changing());
  protected readonly editing = computed(() => this.mode() === 'new' || this.revising());
  /** While changing a registration its contact stays one line until 修改 is pressed. */
  private readonly contactOpen = signal(false);
  protected readonly contactForm = computed(
    () =>
      this.editing() &&
      this.signedIn() &&
      (this.mode() === 'new' || this.contactOpen() || !this.contactLine()),
  );
  protected readonly tag = computed(() => {
    const ev = this.ev();
    return ev ? statusTag(ev, this.now()) : null;
  });
  protected readonly time = computed(() => {
    const ev = this.ev();
    return ev ? eventTime(ev, this.now()) : '';
  });
  protected readonly place = computed(() => this.ev()?.settings?.location.trim() ?? '');
  protected readonly locked = computed(() => {
    const ev = this.ev();
    const r = this.reg();
    return ev && r && !this.revising() ? lockedNote(ev, r, this.now()) : '';
  });
  protected readonly meta = computed(() => {
    const ev = this.ev();
    return ev ? eventMeta(ev, this.now()) : '';
  });
  protected readonly lines = computed(() => {
    const r = this.reg();
    const all = this.store.items().map((i) => itemLine(i, r));
    // Registered: only what the registration holds, as a count.
    return r && !this.editing() ? all.filter((l) => (this.seats().get(l.id) ?? 0) > 0) : all;
  });
  protected readonly estimate = computed(() =>
    estimate(this.store.items(), this.store.discounts(), this.seats(), this.reg()),
  );
  /** With nothing to choose, only the discount already reached is worth a line. */
  protected readonly hint = computed(() =>
    this.editing() || this.mode() === 'closed' || this.estimate().discount > 0n
      ? discountHint(this.store.discounts(), this.estimate())
      : '',
  );
  protected readonly card = computed(() => {
    const r = this.reg();
    return r ? registeredCard(r) : null;
  });
  protected readonly canPay = computed(() => {
    const ev = this.ev();
    return !!ev && acceptedMethods(ev).length > 0;
  });
  protected readonly payments = computed(() => paymentRows(this.reg()?.payments ?? [], this.now()));
  protected readonly askNotice = computed(() => {
    const ev = this.ev();
    return !!ev && this.editing() && this.signedIn() && needsNotice(ev, this.reg());
  });
  protected readonly noticeText = computed(() => (this.ev()?.settings?.noticeText ?? '').trim());
  protected readonly contactLine = computed(() => {
    const c = this.reg()?.contact;
    return c?.handle ? `${platformLabel(c.platform)} · ${c.handle}` : '';
  });
  protected readonly count = computed(() => [...this.seats().values()].filter((q) => q > 0).length);
  /** Anything to save: seats on a new registration, or a change to an existing one. */
  protected readonly changed = computed(() => {
    const r = this.reg();
    if (!r) return true;
    const c = this.contact();
    const saved = r.contact;
    const contactChanged =
      c.platform !== (saved?.platform ?? ContactPlatform.UNSPECIFIED) ||
      c.handle.trim() !== (saved?.handle ?? '') ||
      c.note.trim() !== (saved?.note ?? '');
    return contactChanged || !sameSeats(this.seats(), savedSeats(r));
  });
  protected readonly submitDisabled = computed(
    () =>
      this.signedIn() &&
      (this.count() === 0 || !this.changed() || (this.askNotice() && !this.agreed())),
  );
  protected readonly submitLabel = computed(() => {
    if (!this.signedIn()) return '登入後報名';
    return this.mode() === 'edit' ? '儲存修改' : '報名';
  });
  /** Why a newcomer cannot register: not open yet, or past. */
  protected readonly closedText = computed(() =>
    this.ev()?.effectiveStatus === LifecycleStatus.DRAFT ? '這個活動還沒開放報名' : '報名已截止',
  );
  protected readonly payable = computed(() => formatTwd(this.estimate().payable));
  protected readonly amounts = computed(() => {
    const e = this.estimate();
    const parts = [`小計 ${formatTwd(e.subtotal)}`];
    if (e.discount > 0n) parts.push(`優惠 −${formatTwd(e.discount)}`);
    return parts.join(' · ');
  });

  constructor() {
    pageSubject(() => this.store.event()?.settings?.title, { alone: true });
    this.route.paramMap.pipe(takeUntilDestroyed()).subscribe((params) => {
      const id = params.get('id') ?? '';
      if (id !== this.id()) {
        this.id.set(id);
        void this.load();
      }
    });
    const timer = setInterval(() => this.now.set(new Date()), CLOCK_TICK_MS);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
  }

  protected async load(): Promise<void> {
    this.ready.set(false);
    await this.store.load(this.id());
    if (this.ev()?.id !== this.id()) return;
    this.restart();
    this.ready.set(true);
  }

  /** The seats, contact and agreement as the registration holds them. */
  private restart(): void {
    const r = this.reg();
    this.seats.set(savedSeats(r));
    this.form.setValue(startContact(r, this.auth.user()));
    this.agreed.set(false);
    this.touched.set(new Set());
    this.submitted.set(false);
    this.failure.set('');
    this.changing.set(false);
    this.contactOpen.set(false);
  }

  /** 修改報名: the registration gives way to the form, the same as opening another page. */
  protected revise(): void {
    this.restart();
    this.changing.set(true);
    this.arrival.arrive();
  }

  /** 取消 in the form: back to the registration as it was. */
  protected stopRevising(): void {
    this.restart();
    this.arrival.arrive();
  }

  protected openContact(): void {
    this.contactOpen.set(true);
    this.focusField('platform');
  }

  protected setSeats(itemId: string, quantity: number): void {
    this.seats.update((m) => new Map(m).set(itemId, quantity));
  }

  protected toggleAgreed(event: globalThis.Event): void {
    this.agreed.set((event.target as HTMLInputElement).checked);
  }

  protected leave(field: ContactField): void {
    this.touched.update((s) => new Set(s).add(field));
  }

  protected error(field: ContactField): string {
    const shown = this.submitted() || this.touched().has(field);
    return shown ? (this.contactErrs()[field] ?? '') : '';
  }

  /** 報名 / 儲存修改; a guest signs in first. */
  protected async save(): Promise<void> {
    const ev = this.ev();
    if (!ev || this.sending()) return;
    if (!this.signedIn()) {
      void this.router.navigate(['/login'], { queryParams: { redirect: `/e/${ev.id}` } });
      return;
    }
    this.submitted.set(true);
    this.failure.set('');
    const first = CONTACT_ORDER.find((f) => this.contactErrs()[f]);
    if (first) {
      this.contactOpen.set(true);
      this.focusField(first);
      return;
    }
    const firstTime = !this.reg();
    const c = this.contact();
    this.sending.set(true);
    try {
      const res = await this.events.saveMyRegistration({
        eventId: ev.id,
        items: [...this.seats()]
          .filter(([, q]) => q > 0)
          .map(([eventItemId, quantity]) =>
            create(RegistrationItemInputSchema, { eventItemId, quantity }),
          ),
        contact: create(ContactSchema, {
          platform: c.platform,
          handle: c.handle.trim(),
          note: c.note.trim(),
        }),
        noticeAgreed: this.askNotice() && this.agreed(),
      });
      this.store.setRegistration(res.registration);
      this.restart();
      // The form gave way to the registration: the same as opening another page.
      this.arrival.arrive();
      this.toast.show(firstTime ? '已報名' : '已儲存修改');
      void this.refresh();
    } catch (err) {
      this.failure.set(registrationErrorMessage(err));
      // Seats left changed under us: show the current numbers.
      if (orderErrorDetail(err)?.reason === 'QUANTITY_EXCEEDED') void this.store.load(ev.id);
    } finally {
      this.sending.set(false);
    }
  }

  private focusField(field: ContactField): void {
    setTimeout(() => {
      this.host.nativeElement.querySelector<HTMLElement>(`[data-field="${field}"]`)?.focus();
    });
  }

  /** Reads the seat counts again after a change, keeping what is on screen. */
  private async refresh(): Promise<void> {
    const seats = this.seats();
    await this.store.load(this.id());
    this.seats.set(seats);
  }

  /** 報到 QR: the member's own registration carries its check-in code. */
  protected showQr(): void {
    const r = this.reg();
    if (!r?.checkinCode || this.dialogs.isOpen) return;
    const data = checkinQrData(this.origin, r, this.ev()?.settings?.title || r.eventTitle);
    if (!data.name) data.name = this.auth.user()?.displayName ?? '';
    this.dialogs.open(CheckinQrDialogComponent, { data });
  }

  protected cancel(): void {
    const r = this.reg();
    if (!r) return;
    this.dialogs
      .open(UiConfirmDialog, {
        data: {
          title: '取消這筆報名？',
          body: '報名與還沒確認的付款紀錄會一起刪除，不能復原；之後想參加要重新報名。',
          action: '取消報名',
          run: async () => {
            try {
              await this.events.cancelRegistration(r.id);
            } catch (err) {
              throw new Error(registrationErrorMessage(err), { cause: err });
            }
          },
        },
      })
      .closed.subscribe((done) => {
        if (!done) return;
        this.store.setRegistration(undefined);
        this.restart();
        this.toast.show('已取消報名');
        void this.store.load(this.id());
      });
  }

  protected deletePayment(paymentId: string): void {
    this.dialogs
      .open(UiConfirmDialog, {
        data: {
          title: '刪除這筆付款紀錄？',
          body: '刪除後主辦人就看不到這筆回報，不能復原；之後可以再回報一筆。',
          action: '刪除',
          run: async () => {
            try {
              this.store.setRegistration(await this.events.deleteMyPayment(paymentId));
            } catch (err) {
              throw new Error(registrationErrorMessage(err), { cause: err });
            }
          },
        },
      })
      .closed.subscribe((done) => {
        if (done) this.toast.show('已刪除付款紀錄');
      });
  }
}
