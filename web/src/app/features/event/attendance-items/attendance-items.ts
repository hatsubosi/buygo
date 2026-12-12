import {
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
  stepEntry,
  toggleEntry,
  withEntries,
  type AttendanceEntry,
} from './attendance-view';

/**
 * A registration's attendance (5-9「出席」, shared by the registration
 * list and the 5-12 check-in page): one pressable card per item — the box,
 * the item and its seats, the status — pressing it marks every seat
 * arrived, or back to 0; several seats get a separate −/+ pair. Then
 * 全部到齊, or the 已到齊 tag once all have arrived.
 *
 * It only asks: `changed` carries the SetAttendance entries, with the
 * values on screen as expected. The new values show at once and stay
 * until `busy` goes false again, by which time the page has either put
 * the server's registration in, or kept the old one (the call failed).
 */
@Component({
  selector: 'app-attendance-items',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton, UiIcon, UiTag],
  templateUrl: './attendance-items.html',
  styleUrl: './attendance-items.css',
})
export class AttendanceItemsComponent {
  readonly registration = input.required<Registration>();
  /** The person's name, in every button's accessible name. */
  readonly name = input.required<string>();
  /** A call for this registration is running, or the event is archived. */
  readonly busy = input(false);
  readonly disabled = input(false);
  readonly changed = output<AttendanceEntry[]>();

  /** What was asked and is not answered yet. */
  private readonly asked = signal<AttendanceEntry[] | null>(null);
  /** The item whose 登記 note is open (tap on phones). */
  protected readonly noteOpen = signal('');

  protected readonly shown = computed(() => {
    const asked = this.asked();
    return asked ? withEntries(this.registration(), asked) : this.registration();
  });
  protected readonly cards = computed(() =>
    this.shown().items.map((item) => ({ item, view: attendanceCard(this.name(), item) })),
  );
  protected readonly allIn = computed(() => allArrived(this.shown()));
  protected readonly off = computed(() => this.busy() || this.disabled());

  constructor() {
    // The answer (or the failure) is in once the page is no longer busy.
    effect(() => {
      if (!this.busy()) this.asked.set(null);
    });
  }

  protected toggle(index: number): void {
    this.ask([toggleEntry(this.shown().items[index])]);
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
