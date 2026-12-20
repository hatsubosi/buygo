import { NgTemplateOutlet } from '@angular/common';
import {
  afterNextRender,
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  ElementRef,
  inject,
  Injector,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import type { Registration } from '../../../core/api/gen/buygo/v1/event_pb';
import { Viewport } from '../../../core/layout/viewport';
import { UiButton } from '../../../shared/ui/button/button';
import { UiCollapse } from '../../../shared/ui/collapse/collapse';
import { UiIcon } from '../../../shared/ui/icon/icon';
import { UiTag } from '../../../shared/ui/tag/tag';
import { ArrivedLineComponent } from './arrived-line';
import {
  allArrived,
  allEntries,
  arrivedLine,
  attendanceCard,
  cardMoney,
  pressEntry,
  stepEntry,
  withEntries,
  type AttendanceEntry,
} from './attendance-view';

/** How long the stamp is left to be seen before the items fold away under it. */
export const FOLD_WAIT_MS = 700;

/**
 * One registration as the organizer works on it (the list of 報名與出席 and
 * the check-in page): who it is, one row per item to record who arrived, what
 * is still owed, and a place for the page's own payment action.
 *
 * Attendance (「出席」): pressing an item's row ticks its one seat, or unticks
 * it. With several seats a press is one more arrived, up to all of them and
 * no further; a separate −/+ pair corrects the count. Then 全部到齊, or the
 * 已到齊 stamp once all have arrived: it comes down when that happens on this
 * screen. With `folds` (a list of registrations) the items then fold into one
 * line, 「入場 ×2、午餐便當，都到了」 and 展開, under 900px only: a phone list
 * gets short as people arrive, a wide one stays a table.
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
  imports: [ArrivedLineComponent, NgTemplateOutlet, UiButton, UiCollapse, UiIcon, UiTag],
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
  /** 全部到齊 is the main thing to press here (the scan panel): a primary button. */
  readonly main = input(false, { transform: booleanAttribute });
  /** A call for this registration is running. */
  readonly busy = input(false);
  /** Nothing can change (the event is archived): no attendance, and the name opens nothing. */
  readonly disabled = input(false);
  /** One row of a list from 900px. */
  readonly wide = input(false, { transform: booleanAttribute });
  /** Under 900px, fold the items into one line once everyone is in. */
  readonly folds = input(false, { transform: booleanAttribute });
  /** The event's item ids in the order of the list's columns; null when the items do not line up. */
  readonly columns = input<readonly string[] | null>(null);
  /** What went wrong with the last change. */
  readonly error = input('');
  readonly changed = output<AttendanceEntry[]>();
  /** The name was pressed (修改報名). */
  readonly opened = output<void>();

  private readonly viewport = inject(Viewport);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;

  /** What was asked and is not answered yet. */
  private readonly asked = signal<AttendanceEntry[] | null>(null);
  /** The items are put away (it shows only where the card folds). */
  private readonly tucked = signal(false);
  /** Everyone arrived while this card was on screen: the stamp comes down. */
  protected readonly stamped = signal(false);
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
  protected readonly folded = computed(
    () => this.folds() && !this.viewport.wide() && this.allIn() && this.tucked(),
  );
  protected readonly arrivedLine = computed(() => arrivedLine(this.shown()));
  protected readonly off = computed(() => this.busy() || this.disabled());
  protected readonly money = computed(() => cardMoney(this.registration()));

  constructor() {
    // The answer (or the failure) is in once the page is no longer busy.
    effect(() => {
      if (!this.busy()) this.asked.set(null);
    });

    // A card that arrives with everyone in is folded already. One that fills
    // up here gets the stamp, and folds once the stamp has been seen (at once
    // when the device asks for less motion). Taking anyone off opens it.
    let was: boolean | null = null;
    let timer: ReturnType<typeof setTimeout> | undefined;
    effect(() => {
      const all = this.allIn();
      untracked(() => {
        if (was === null) {
          this.tucked.set(all);
        } else if (all && !was) {
          this.stamped.set(true);
          if (this.viewport.calm()) this.tuck();
          else timer = setTimeout(() => this.tuck(), FOLD_WAIT_MS);
        } else if (!all) {
          clearTimeout(timer);
          this.tucked.set(false);
          this.stamped.set(false);
        }
        was = all;
      });
    });
    inject(DestroyRef).onDestroy(() => clearTimeout(timer));
  }

  /** 展開: the items again, with the keyboard on the first of them. */
  protected unfold(): void {
    this.tucked.set(false);
    this.focusNext('.press');
  }

  private tuck(): void {
    const within = this.host.querySelector('.items')?.contains(document.activeElement) ?? false;
    this.tucked.set(true);
    // The row that was pressed is about to be hidden: the keyboard goes to 展開.
    if (within && this.folded()) this.focusNext('app-arrived-line button');
  }

  private focusNext(selector: string): void {
    afterNextRender(() => this.host.querySelector<HTMLElement>(selector)?.focus(), {
      injector: this.injector,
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
