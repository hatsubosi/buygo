import {
  ChangeDetectionStrategy,
  Component,
  computed,
  type ElementRef,
  inject,
  type OnDestroy,
  type OnInit,
  signal,
  viewChild,
} from '@angular/core';
import { create } from '@bufbuild/protobuf';
import { ActivatedRoute } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { ContactSchema, LifecycleStatus } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  RegistrationItemInputSchema,
  type EventItem,
  type ListEventRegistrationsResponse,
  type Registration,
} from '../../../../core/api/gen/buygo/v1/event_pb';
import { EventService } from '../../../../core/event/event.service';
import { registrantName } from '../../../../core/event/registrant-name';
import { registrationErrorMessage } from '../../../../core/event/registration-error';
import { Busy } from '../../../../core/layout/busy';
import { FavoritesService } from '../../../../core/user/favorites.service';
import { UiAlert } from '../../../../shared/ui/alert/alert';
import { UiBottomBar } from '../../../../shared/ui/bottom-bar/bottom-bar';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiConfirmDialog, type UiConfirmData } from '../../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiFilters } from '../../../../shared/ui/filters/filters';
import { UiIcon } from '../../../../shared/ui/icon/icon';
import { UiMore } from '../../../../shared/ui/more/more';
import { UiPage, UiPageHeader } from '../../../../shared/ui/page/page';
import { UiReread } from '../../../../shared/ui/reread/reread';
import { UiSheet } from '../../../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import { UiTag } from '../../../../shared/ui/tag/tag';
import { UiEmpty, UiLoadError, UiNotFound } from '../../../../shared/ui/state-card/state-card';
import { loadErrorReason, rpcErrorText } from '../../../../shared/utils/rpc-error';
import { cardMoney, type AttendanceEntry } from '../../../event/registration-card/attendance-view';
import { RegistrationCardComponent } from '../../../event/registration-card/registration-card';
import {
  RecordPaymentDialogComponent,
  type RecordPaymentData,
} from '../../group-buy/orders/record-payment-dialog';
import { groupBuyIdOf } from '../../group-buy/progress/group-buy-id';
import { EventFrameState } from '../event-frame.state';
import { PaymentRecordsDialogComponent, type PaymentRecordsData } from './payment-records-dialog';
import { RegistrationDialogComponent, type RegistrationDialogData } from './registration-dialog';
import { ScanPanelComponent, type ScanFound } from './scan-panel/scan-panel';
import {
  chipFilter,
  itemColumns,
  itemTotals,
  registrationChips,
  registrationRow,
  type ChipKey,
} from './registrations-view';
import { WalkInDialogComponent, type WalkInDialogData } from './walk-in-dialog';

/** How long a typed search waits before it is sent. */
export const SEARCH_DELAY_MS = 300;
/** Registrations read per page while looking for one user's (替別人報名). */
const LOOKUP_PAGE = 200;

export const ARCHIVED_TEXT = '活動已封存，出席紀錄不能再改';
export const STALE_TEXT = '剛剛有別人改過，已更新為最新的數字';
export const UNSURE_ADD_TEXT = '不確定有沒有加上。請先關掉這個視窗看名單，沒有再加一次。';

/** Whether the request may have been carried out although no answer came back. */
function outcomeUnknown(err: unknown): boolean {
  if (!(err instanceof ConnectError)) return true;
  return [Code.Unavailable, Code.Unknown, Code.DeadlineExceeded, Code.Canceled].includes(err.code);
}

/** The seats chosen in a dialog, as the request sends them. */
function itemInputs(seats: ReadonlyMap<string, number>) {
  return [...seats]
    .filter(([, q]) => q > 0)
    .map(([eventItemId, quantity]) =>
      create(RegistrationItemInputSchema, { eventItemId, quantity }),
    );
}

/**
 * /manage/e/:id/registrations: each item's arrived and registered seats, a
 * search, the filters, and one card per registration (app-registration-card)
 * with its attendance and what it owes. Pressing a name opens 修改報名, which
 * also holds 移除報名; 現場報名 adds someone who has no account. From 900px the cards are rows under one header, one
 * column per item while they are few enough to line up.
 *
 * 掃報到碼 (the bar at the bottom of a phone, beside the heading from 900px)
 * opens the scan panel over the page. Whoever is scanned is shown there as
 * the same registration the list holds: what is recorded in the panel is
 * recorded in the list, through the same calls.
 */
@Component({
  selector: 'app-registrations-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    RegistrationCardComponent,
    ScanPanelComponent,
    UiAlert,
    UiBottomBar,
    UiButton,
    UiEmpty,
    UiFilters,
    UiIcon,
    UiLoadError,
    UiMore,
    UiNotFound,
    UiPage,
    UiPageHeader,
    UiReread,
    UiSheet,
    UiSkeleton,
    UiTag,
  ],
  templateUrl: './registrations-page.component.html',
  styleUrl: './registrations-page.component.css',
})
export class RegistrationsPageComponent implements OnInit, OnDestroy {
  private readonly events = inject(EventService);
  private readonly favorites = inject(FavoritesService);
  private readonly frame = inject(EventFrameState, { optional: true });
  private readonly dialog = inject(UiDialog);
  private readonly pageBusy = inject(Busy);
  private readonly route = inject(ActivatedRoute);

  protected readonly id = groupBuyIdOf(this.route);
  protected readonly archivedText = ARCHIVED_TEXT;

  protected readonly loading = signal(true);
  protected readonly loadingMore = signal(false);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  /** The roster is on screen (read, or kept from before a failed reload): only then can a registration be added. */
  protected readonly listShown = computed(
    () => !this.loading() && !(this.loadFailed() && this.registrations().length === 0),
  );
  protected readonly items = signal<readonly EventItem[]>([]);
  protected readonly chip = signal<ChipKey>('all');
  protected readonly query = signal(this.route.snapshot.queryParamMap.get('q') ?? '');
  protected readonly registrations = signal<Registration[]>([]);
  protected readonly total = signal(0);
  private readonly counts = signal<ListEventRegistrationsResponse | null>(null);
  /** Registrations whose SetAttendance call is running. */
  protected readonly busy = signal<ReadonlySet<string>>(new Set());
  protected readonly errors = signal<Readonly<Record<string, string>>>({});

  /** The scan panel is open. */
  protected readonly scanning = signal(false);
  /** Whoever was scanned last, with the code that found them. */
  private readonly scanned = signal<ScanFound | null>(null);
  protected readonly scannedRow = computed(() => {
    const r = this.scanned()?.registration;
    if (!r) return null;
    return {
      ...registrationRow(r),
      money: cardMoney(r),
      // Still owes money: 記一筆現場收款 is offered (as on the check-in page).
      owes: (r.summary?.difference ?? 0n) > 0n,
    };
  });
  private readonly searchField = viewChild<ElementRef<HTMLInputElement>>('searchField');

  protected readonly archived = computed(
    () => this.frame?.event()?.effectiveStatus === LifecycleStatus.ARCHIVED,
  );
  protected readonly chips = computed(() =>
    registrationChips(this.counts(), this.items()).map((c) => ({
      value: c.key,
      label: c.label,
      count: c.count,
    })),
  );
  /** The widths of the items' columns from 900px; null when they do not line up. */
  protected readonly columns = computed(() => itemColumns(this.items()));
  protected readonly itemIds = computed(() => this.items().map((i) => i.id));
  protected readonly totals = computed(() => {
    const chip = this.chip();
    const chosen = chip.startsWith('item:') ? chip.slice(5) : '';
    return itemTotals(this.counts()?.attendance ?? [], this.items(), chosen);
  });
  protected readonly rows = computed(() => this.registrations().map(registrationRow));
  protected readonly filtered = computed(() => this.chip() !== 'all' || !!this.query().trim());

  private generation = 0;
  private timer?: ReturnType<typeof setTimeout>;

  ngOnInit(): void {
    void this.load();
  }

  ngOnDestroy(): void {
    clearTimeout(this.timer);
  }

  /** Choosing a chip applies it again, even the chosen one (rows kept under 還沒到齊 go). */
  protected pick(key: ChipKey): void {
    this.chip.set(key);
    void this.load();
  }

  protected search(event: Event): void {
    this.query.set((event.target as HTMLInputElement).value);
    clearTimeout(this.timer);
    this.timer = setTimeout(() => void this.load(), SEARCH_DELAY_MS);
  }

  protected clearFilters(): void {
    clearTimeout(this.timer);
    this.query.set('');
    this.pick('all');
  }

  /** Reads the items and the first page for the current chip and search. */
  async load(): Promise<void> {
    const generation = ++this.generation;
    // Rows (or the empty list) already on screen stay while they are read again.
    const keep = !(this.registrations().length === 0 && !this.counts());
    this.loading.set(!keep);
    this.loadFailed.set(null);
    this.frame?.reopen(this.id);
    try {
      const reading = Promise.all([this.events.getEvent(this.id), this.read(0)]);
      const [event, res] = await (keep ? this.pageBusy.reread(reading) : reading);
      if (generation !== this.generation) return;
      this.items.set(event.items);
      this.registrations.set(res.registrations);
      this.total.set(res.pageInfo?.total ?? res.registrations.length);
      this.counts.set(res);
      this.errors.set({});
    } catch (err) {
      if (generation !== this.generation) return;
      if (err instanceof ConnectError && err.code === Code.NotFound) this.notFound.set(true);
      else this.loadFailed.set({ reason: loadErrorReason(err) });
    } finally {
      if (generation === this.generation) this.loading.set(false);
    }
  }

  protected async more(): Promise<void> {
    if (this.loadingMore()) return;
    const generation = this.generation;
    this.loadingMore.set(true);
    try {
      const res = await this.read(this.registrations().length);
      if (generation !== this.generation) return;
      this.registrations.update((list) => [...list, ...res.registrations]);
      this.total.set(res.pageInfo?.total ?? this.total());
    } catch (err) {
      this.loadFailed.set({ reason: loadErrorReason(err) });
    } finally {
      this.loadingMore.set(false);
    }
  }

  protected scan(): void {
    if (this.archived()) return;
    this.scanned.set(null);
    this.scanning.set(true);
  }

  /** The panel read a code: a registration of this event (the list takes its numbers too), or none. */
  protected scanFound(found: ScanFound | null): void {
    this.scanned.set(found);
    if (found) this.put(found.registration);
  }

  protected scanClosed(how: 'back' | 'search'): void {
    this.scanning.set(false);
    this.scanned.set(null);
    // The panel hands the keyboard back to the button that opened it; this comes after.
    if (how === 'search') setTimeout(() => this.searchField()?.nativeElement.focus());
  }

  /** 記一筆現場收款 in the scan panel: the proxy record (AddRegistrationPayment), confirmed at once. */
  protected record(r: Registration): void {
    const ev = this.frame?.event();
    if (!ev || this.archived() || this.dialog.isOpen) return;
    const data: RecordPaymentData = {
      groupBuy: ev,
      order: r,
      now: () => new Date(),
      run: async (payment) => {
        try {
          this.put(await this.events.addRegistrationPayment(r.id, payment));
        } catch (err) {
          throw new Error(registrationErrorMessage(err), { cause: err });
        }
        void this.refreshCounts();
        void this.frame?.refresh().catch(() => undefined);
      },
    };
    this.dialog.open(RecordPaymentDialogComponent, { data, sheetOnPhone: true });
  }

  /** SetAttendance with the values on screen as expected; that registration waits meanwhile. */
  protected async attend(r: Registration, entries: AttendanceEntry[]): Promise<void> {
    if (this.busy().has(r.id) || this.archived()) return;
    this.busy.update((s) => new Set(s).add(r.id));
    this.setError(r.id, '');
    try {
      this.put(await this.events.setAttendance(r.id, entries));
      void this.refreshCounts();
    } catch (err) {
      if (err instanceof ConnectError && err.code === Code.Aborted) {
        await this.reread(r.id);
        this.setError(r.id, STALE_TEXT);
      } else {
        this.setError(r.id, registrationErrorMessage(err));
      }
    } finally {
      this.busy.update((s) => {
        const next = new Set(s);
        next.delete(r.id);
        return next;
      });
    }
  }

  protected adjust(r?: Registration): void {
    // A walk-in has no user to look up and no contact: its own dialog.
    if (r?.walkIn) {
      this.walkIn(r);
      return;
    }
    let removing: Registration | undefined;
    const data: RegistrationDialogData = {
      items: this.items(),
      registration: r,
      // One dialog at a time: the question comes up once this one has closed.
      remove: (registration) => (removing = registration),
      lookup: (userId) => this.lookup(userId),
      find: (userId) => this.find(userId),
      run: async (userId, seats, contact) => {
        try {
          return await this.events.adjustRegistration(
            this.id,
            userId,
            itemInputs(seats),
            create(ContactSchema, {
              platform: contact.platform,
              handle: contact.handle.trim(),
              note: contact.note.trim(),
            }),
          );
        } catch (err) {
          throw new Error(registrationErrorMessage(err), { cause: err });
        }
      },
    };
    this.dialog
      .open<RegistrationDialogComponent, RegistrationDialogData, Registration>(
        RegistrationDialogComponent,
        { data, size: 'form', sheetOnPhone: true },
      )
      .closed.subscribe((saved) => this.afterDialog(removing, !!saved));
  }

  /** 現場報名, or 修改報名 of a walk-in (RG-21, RG-22). */
  protected walkIn(r?: Registration): void {
    let removing: Registration | undefined;
    let unsure = false;
    const data: WalkInDialogData = {
      items: this.items(),
      registration: r,
      remove: (registration) => (removing = registration),
      run: async (name, seats, note) => {
        try {
          return r
            ? await this.events.updateWalkInRegistration(r.id, name, itemInputs(seats), note)
            : await this.events.addWalkInRegistration(this.id, name, itemInputs(seats), note);
        } catch (err) {
          // It may have been saved: the list says, and a resent add would be a second person.
          if (outcomeUnknown(err)) {
            unsure = true;
            void this.load();
            if (!r) throw new Error(UNSURE_ADD_TEXT, { cause: err });
          }
          throw new Error(registrationErrorMessage(err), { cause: err });
        }
      },
    };
    this.dialog
      .open<WalkInDialogComponent, WalkInDialogData, Registration>(WalkInDialogComponent, {
        data,
        size: 'form',
        sheetOnPhone: true,
      })
      .closed.subscribe((saved) => this.afterDialog(removing, !!saved || unsure));
  }

  /** Once a registration's dialog has closed: ask about a removal, or read the list again. */
  private afterDialog(removing: Registration | undefined, changed: boolean): void {
    if (removing) {
      this.remove(removing);
      return;
    }
    if (!changed) return;
    void this.load();
    void this.frame?.refresh().catch(() => undefined);
  }

  protected payments(r: Registration): void {
    const ev = this.frame?.event();
    if (!ev) return;
    const data: PaymentRecordsData = {
      event: ev,
      registration: r,
      now: () => new Date(),
      add: async (payment) => {
        try {
          return await this.events.addRegistrationPayment(r.id, payment);
        } catch (err) {
          throw new Error(registrationErrorMessage(err), { cause: err });
        }
      },
      changed: (next) => {
        this.put(next);
        void this.refreshCounts();
        void this.frame?.refresh().catch(() => undefined);
      },
    };
    this.dialog.open(PaymentRecordsDialogComponent, { data, size: 'form', sheetOnPhone: true });
  }

  /** 移除報名, asked from 修改報名 (it refuses there once seats have arrived, RG-10). */
  private remove(r: Registration): void {
    const data: UiConfirmData = {
      title: `移除 ${registrantName(r)} 的報名？`,
      body: '報名與付款紀錄會一起刪除；收過錢的要先記一筆退款。',
      action: '移除報名',
      run: async () => {
        try {
          await this.events.removeRegistration(r.id);
        } catch (err) {
          throw new Error(registrationErrorMessage(err), { cause: err });
        }
      },
    };
    this.dialog.open(UiConfirmDialog, { data }).closed.subscribe((done) => {
      if (!done) return;
      void this.load();
      void this.frame?.refresh().catch(() => undefined);
    });
  }

  private async lookup(userId: string) {
    try {
      const user = await this.favorites.lookupUser(userId);
      if (!user) throw new ConnectError('', Code.NotFound);
      return user;
    } catch (err) {
      const missing = '找不到這位使用者，請確認 ID 是否完整';
      throw new Error(
        rpcErrorText(err, { [Code.NotFound]: missing, [Code.InvalidArgument]: missing }),
        { cause: err },
      );
    }
  }

  /** Reads every registration of the event (no search), looking for this user's. */
  private async find(userId: string): Promise<Registration | undefined> {
    for (let offset = 0; ; offset += LOOKUP_PAGE) {
      const res = await this.events.listRegistrations(this.id, { offset, limit: LOOKUP_PAGE });
      const hit = res.registrations.find((r) => r.user?.id === userId);
      if (hit) return hit;
      const total = res.pageInfo?.total ?? 0;
      if (res.registrations.length === 0 || offset + res.registrations.length >= total) {
        return undefined;
      }
    }
  }

  /**
   * Puts the server's registration in place, in the list (it stays even if it
   * no longer matches the chip) and in the scan panel when it is the one there.
   */
  private put(next: Registration): void {
    this.registrations.update((list) => list.map((r) => (r.id === next.id ? next : r)));
    this.scanned.update((s) => (s?.registration.id === next.id ? { ...s, registration: next } : s));
  }

  /**
   * After 剛剛有別人改過: reads the rows on screen again (there is no
   * single-registration read for managers) and takes this one's numbers.
   */
  private async reread(id: string): Promise<void> {
    try {
      const res = await this.events.listRegistrations(this.id, {
        ...this.filter(),
        limit: Math.max(this.registrations().length, 1),
      });
      const fresh = res.registrations.find((r) => r.id === id);
      if (fresh) this.put(fresh);
      this.counts.set(res);
      // The one in the scan panel may not be among the rows on screen: its code reads it.
      const scanned = this.scanned();
      if (!fresh && scanned?.registration.id === id) {
        this.put(await this.events.registrationByCheckinCode(scanned.code));
      }
    } catch {
      // The message says to look again; the old numbers stay.
    }
  }

  /** Only the head's totals and the chips' numbers: one row is enough. */
  private async refreshCounts(): Promise<void> {
    try {
      this.counts.set(await this.events.listRegistrations(this.id, { ...this.filter(), limit: 1 }));
    } catch {
      // Stale numbers until the next load.
    }
  }

  private setError(id: string, message: string): void {
    this.errors.update((e) => {
      const next = { ...e };
      if (message) next[id] = message;
      else delete next[id];
      return next;
    });
  }

  private filter() {
    return { ...chipFilter(this.chip()), query: this.query().trim() };
  }

  private read(offset: number) {
    return this.events.listRegistrations(this.id, { ...this.filter(), offset });
  }
}
