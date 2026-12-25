import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  type OnInit,
  signal,
} from '@angular/core';
import { ActivatedRoute } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { LifecycleStatus } from '../../core/api/gen/buygo/v1/common_pb';
import type { Event, Registration } from '../../core/api/gen/buygo/v1/event_pb';
import { AuthService } from '../../core/auth/auth.service';
import { EventService } from '../../core/event/event.service';
import { registrantName } from '../../core/event/registrant-name';
import { registrationErrorMessage } from '../../core/event/registration-error';
import { UiAlert } from '../../shared/ui/alert/alert';
import { UiButton } from '../../shared/ui/button/button';
import { UiDialog } from '../../shared/ui/dialog/dialog.service';
import { UiPage, UiPageHeader } from '../../shared/ui/page/page';
import { UiSheet } from '../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiLoadError, UiNotFound } from '../../shared/ui/state-card/state-card';
import { UiSummary, UiSummaryLine } from '../../shared/ui/summary/summary';
import { UiTag } from '../../shared/ui/tag/tag';
import { loadErrorReason } from '../../shared/utils/rpc-error';
import type { AttendanceEntry } from '../event/registration-card/attendance-view';
import { RegistrationCardComponent } from '../event/registration-card/registration-card';
import { platformLabel } from '../groupbuy/checkout';
import {
  RecordPaymentDialogComponent,
  type RecordPaymentData,
} from '../manage/group-buy/orders/record-payment-dialog';
import {
  ARCHIVED_TEXT,
  STALE_TEXT,
} from '../manage/event/registrations/registrations-page.component';
import { checkinMoney, lastRecorded } from './checkin-view';

export const CHECKIN_NOT_FOUND_TEXT = '找不到這筆報名，或你不是這個活動的主辦人或管理員';

/**
 * /checkin/:code: what a manager opens by scanning a
 * registrant's 報到 QR. The registrant, their contact, attendance per item
 * (the registration card, 全部到齊 included), the money, and 記一筆現場收款
 * while something is owed. It stays put after every change so the manager
 * can check it. The route's authGuard sends a guest to log in and back.
 */
@Component({
  selector: 'app-checkin-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    RegistrationCardComponent,
    UiAlert,
    UiButton,
    UiLoadError,
    UiNotFound,
    UiPage,
    UiPageHeader,
    UiSheet,
    UiSkeleton,
    UiSummary,
    UiSummaryLine,
    UiTag,
  ],
  templateUrl: './checkin-page.component.html',
  styleUrl: './checkin-page.component.css',
})
export class CheckinPageComponent implements OnInit {
  private readonly events = inject(EventService);
  private readonly dialog = inject(UiDialog);
  private readonly auth = inject(AuthService);
  /** 我經營的 opens only for someone who manages something. */
  protected readonly manages = computed(() => !!this.auth.user()?.managesAnything);
  private readonly code = inject(ActivatedRoute).snapshot.paramMap.get('code') ?? '';

  protected readonly notFoundText = CHECKIN_NOT_FOUND_TEXT;
  protected readonly archivedText = ARCHIVED_TEXT;
  protected readonly loading = signal(true);
  protected readonly notFound = signal(false);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly registration = signal<Registration | null>(null);
  protected readonly event = signal<Event | null>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal('');

  protected readonly name = computed(() => {
    const r = this.registration();
    return r ? registrantName(r) : '';
  });
  protected readonly contact = computed(() => {
    const c = this.registration()?.contact;
    return c && c.handle ? `${platformLabel(c.platform)} · ${c.handle}` : '';
  });
  protected readonly note = computed(() => this.registration()?.contact?.note?.trim() ?? '');
  protected readonly last = computed(() => {
    const r = this.registration();
    return r ? lastRecorded(r) : '';
  });
  protected readonly money = computed(() => {
    const r = this.registration();
    return r ? checkinMoney(r) : null;
  });
  protected readonly archived = computed(
    () => this.event()?.effectiveStatus === LifecycleStatus.ARCHIVED,
  );
  /** The person is on screen: the heading is theirs (nothing is drawn for it until then). */
  protected readonly shown = computed(
    () => !this.loading() && !this.notFound() && !this.loadFailed() && !!this.registration(),
  );
  protected readonly back = computed(() => {
    const r = this.registration();
    if (r) return ['/manage/e', r.eventId, 'registrations'];
    return this.manages() ? '/manage' : '/';
  });
  protected readonly title = computed(
    () => this.event()?.settings?.title || this.registration()?.eventTitle || '',
  );

  ngOnInit(): void {
    void this.load();
  }

  protected async load(): Promise<void> {
    this.loading.set(true);
    this.loadFailed.set(null);
    try {
      const r = await this.events.registrationByCheckinCode(this.code);
      this.registration.set(r);
      // The registration says which event; its status decides whether anything can change.
      this.event.set((await this.events.getEvent(r.eventId)).event ?? null);
    } catch (err) {
      if (err instanceof ConnectError && err.code === Code.NotFound) this.notFound.set(true);
      else this.loadFailed.set({ reason: loadErrorReason(err) });
    } finally {
      this.loading.set(false);
    }
  }

  /** SetAttendance with the values on screen as expected; the page stays where it is. */
  protected async attend(entries: AttendanceEntry[]): Promise<void> {
    const r = this.registration();
    if (!r || this.busy() || this.archived()) return;
    this.busy.set(true);
    this.error.set('');
    try {
      this.registration.set(await this.events.setAttendance(r.id, entries));
    } catch (err) {
      if (err instanceof ConnectError && err.code === Code.Aborted) {
        await this.reread();
        this.error.set(STALE_TEXT);
      } else {
        this.error.set(registrationErrorMessage(err));
      }
    } finally {
      this.busy.set(false);
    }
  }

  /** 記一筆現場收款: the proxy record (AddRegistrationPayment), confirmed at once. */
  protected record(): void {
    const r = this.registration();
    const ev = this.event();
    if (!r || !ev || this.dialog.isOpen) return;
    const data: RecordPaymentData = {
      groupBuy: ev,
      order: r,
      now: () => new Date(),
      run: async (payment) => {
        try {
          this.registration.set(await this.events.addRegistrationPayment(r.id, payment));
        } catch (err) {
          throw new Error(registrationErrorMessage(err), { cause: err });
        }
      },
    };
    this.dialog.open(RecordPaymentDialogComponent, { data, sheetOnPhone: true });
  }

  private async reread(): Promise<void> {
    try {
      this.registration.set(await this.events.registrationByCheckinCode(this.code));
    } catch {
      // The message says to look again; the old numbers stay.
    }
  }
}
