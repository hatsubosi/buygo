import { NgTemplateOutlet } from '@angular/common';
import {
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  input,
  output,
  signal,
} from '@angular/core';
import type { Registration } from '../../../core/api/gen/buygo/v1/event_pb';
import { UiButton } from '../../../shared/ui/button/button';
import { UiIcon } from '../../../shared/ui/icon/icon';
import { UiTag } from '../../../shared/ui/tag/tag';
import {
  allArrived,
  allEntries,
  attendanceCard,
  cardMoney,
  pressEntry,
  stepEntry,
  withEntries,
  type AttendanceEntry,
} from './attendance-view';

/**
 * One registration as the organizer works on it (the list of 報名與出席 and
 * the check-in page): who it is, one row per item to record who arrived, what
 * is still owed, and a place for the page's own payment action.
 *
 * Attendance (「出席」): pressing an item's row ticks its one seat, or unticks
 * it. With several seats a press is one more arrived, up to all of them and
 * no further; a separate −/+ pair corrects the count. Then 全部到齊, or the
 * 已到齊 stamp once all have arrived.
 *
 * It only asks: `changed` carries the SetAttendance entries, with the values
 * on screen as expected, and `opened` says the name was pressed. The new
 * values show at once and stay until `busy` goes false again, by which time
 * the page has either put the server's registration in, or kept the old one
 * (the call failed).
 *
 * `wide` lays it out as one row of a list from 900px: the person, the items,
 * the payment, 全部到齊. With `columns` (the event's item ids, in order) each
 * item sits in the column of that id and its name is left to the list's
 * header; the list sets the column widths in `--reg-cols`.
 *
 * `bare` leaves only the attendance, for a page that is about this one person.
 *
 * `<app-registration-card wide [registration]="r" name="Mia" (changed)="attend(r, $event)">
 *    <button cardAction uiButton="text" size="small">付款紀錄</button>
 *  </app-registration-card>`
 */
@Component({
  selector: 'app-registration-card',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NgTemplateOutlet, UiButton, UiIcon, UiTag],
  templateUrl: './registration-card.html',
  styleUrl: './registration-card.css',
  host: {
    '[class.card--wide]': 'wide()',
    '[class.card--aligned]': 'wide() && !!columns()',
    '[class.card--bare]': 'bare()',
    '[class.card--done]': 'allIn()',
  },
})
export class RegistrationCardComponent {
  readonly registration = input.required<Registration>();
  /** The person's name: shown, and in every button's accessible name. */
  readonly name = input.required<string>();
  /** 「LINE · hua_tw」 under the name. */
  readonly contact = input('');
  /**
   * Only the attendance: the page around it says who it is and shows the
   * money itself (the check-in page). 全部到齊 then goes under the items.
   */
  readonly bare = input(false, { transform: booleanAttribute });
  /** A call for this registration is running. */
  readonly busy = input(false);
  /** Nothing can change (the event is archived): no attendance, and the name opens nothing. */
  readonly disabled = input(false);
  /** One row of a list from 900px. */
  readonly wide = input(false, { transform: booleanAttribute });
  /** The event's item ids in the order of the list's columns; null when the items do not line up. */
  readonly columns = input<readonly string[] | null>(null);
  /** What went wrong with the last change. */
  readonly error = input('');
  readonly changed = output<AttendanceEntry[]>();
  /** The name was pressed (修改報名). */
  readonly opened = output<void>();

  /** What was asked and is not answered yet. */
  private readonly asked = signal<AttendanceEntry[] | null>(null);
  /** The item whose 登記 note is open (tap on phones). */
  protected readonly noteOpen = signal('');

  protected readonly shown = computed(() => {
    const asked = this.asked();
    return asked ? withEntries(this.registration(), asked) : this.registration();
  });
  protected readonly cards = computed(() => {
    const columns = this.wide() ? this.columns() : null;
    return this.shown().items.map((item) => {
      const at = columns ? columns.indexOf(item.eventItemId) : -1;
      return {
        view: attendanceCard(this.name(), item),
        column: at >= 0 ? String(at + 1) : null,
      };
    });
  });
  protected readonly allIn = computed(() => allArrived(this.shown()));
  protected readonly off = computed(() => this.busy() || this.disabled());
  protected readonly money = computed(() => cardMoney(this.registration()));

  constructor() {
    // The answer (or the failure) is in once the page is no longer busy.
    effect(() => {
      if (!this.busy()) this.asked.set(null);
    });
  }

  protected press(index: number): void {
    const entry = pressEntry(this.shown().items[index]);
    if (entry) this.ask([entry]);
  }

  protected step(index: number, by: 1 | -1): void {
    const entry = stepEntry(this.shown().items[index], by);
    if (entry) this.ask([entry]);
  }

  protected all(): void {
    this.ask(allEntries(this.shown()));
  }

  protected toggleNote(itemId: string): void {
    this.noteOpen.update((id) => (id === itemId ? '' : itemId));
  }

  private ask(entries: AttendanceEntry[]): void {
    if (this.off() || entries.length === 0) return;
    this.asked.set(entries);
    this.changed.emit(entries);
  }
}
