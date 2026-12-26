import { NgTemplateOutlet } from '@angular/common';
import {
  afterNextRender,
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  ElementRef,
  inject,
  Injector,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import type { TrackingNumber } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { orderErrorMessage } from '../../../../core/groupbuy/order-error';
import { ManagerService } from '../../../../core/manager/manager.service';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiConfirmDialog } from '../../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';
import { UiSheet } from '../../../../shared/ui/sheet/sheet';

/** What the numbers belong to: a group buy (sent from overseas) or one order (sent in Taiwan). */
export interface TrackingTarget {
  case: 'groupBuyId' | 'orderId';
  value: string;
}

export const TRACKING_NUMBER_MAX = 40;
export const TRACKING_NOTE_MAX = 30;

/**
 * The tracking numbers of one group buy (overseas) or one order (domestic),
 * recorded by the organizers. Every add, edit and delete is sent on its own;
 * the host keeps the list and takes the new one from `changed`. Empty, it is
 * the same sheet with one quiet line, like the sheets beside it.
 */
@Component({
  selector: 'app-tracking-numbers',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NgTemplateOutlet, ReactiveFormsModule, UiButton, UiField, UiInput, UiSheet],
  host: { 'data-testid': 'tracking-numbers', '[class.bare]': 'bare()' },
  templateUrl: './tracking-numbers.html',
  styleUrl: './tracking-numbers.css',
})
export class TrackingNumbersComponent {
  private readonly manager = inject(ManagerService);
  private readonly dialog = inject(UiDialog);
  private readonly injector = inject(Injector);
  private readonly el = inject<ElementRef<HTMLElement>>(ElementRef);

  readonly heading = input.required<string>();
  /**
   * Inside something that already names it (a fold): no sheet frame and no
   * heading, and 「新增」 is a line of its own under the list, gone while the form is open.
   */
  readonly bare = input(false, { transform: booleanAttribute });
  /** The list as the host holds it. */
  readonly numbers = input.required<readonly TrackingNumber[]>();
  readonly target = input.required<TrackingTarget>();
  /** 20 for a group buy, 5 for an order. */
  readonly cap = input.required<number>();
  /** The whole list after a change went through. */
  readonly changed = output<TrackingNumber[]>();

  protected readonly numberMax = TRACKING_NUMBER_MAX;
  protected readonly noteMax = TRACKING_NOTE_MAX;

  protected readonly form = new FormGroup({
    number: new FormControl('', { nonNullable: true }),
    note: new FormControl('', { nonNullable: true }),
  });
  private readonly value = toSignal(this.form.valueChanges, {
    initialValue: this.form.getRawValue(),
  });
  protected readonly formOpen = signal(false);
  /** The number being edited; null adds a new one. */
  protected readonly editing = signal<TrackingNumber | null>(null);
  protected readonly tried = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal('');

  protected readonly numberError = computed(() =>
    this.tried() && !(this.value().number ?? '').trim() ? '請填寫追蹤號碼' : '',
  );
  protected readonly full = computed(() => this.numbers().length >= this.cap());

  private readonly numberInput = viewChild<ElementRef<HTMLInputElement>>('numberInput');
  /** Bumped when the target changes, so an answer for the old one is dropped. */
  private epoch = 0;

  constructor() {
    // Another group buy or order: nothing typed for the old one stays.
    effect(() => {
      const { case: kind, value } = this.target();
      void kind;
      void value;
      untracked(() => this.reset());
    });
    // The edited number is gone from the list (the host read it again): close the form.
    effect(() => {
      const editing = this.editing();
      if (editing && !this.numbers().some((n) => n.id === editing.id)) {
        untracked(() => this.close(false));
      }
    });
  }

  private reset(): void {
    this.epoch++;
    this.busy.set(false);
    this.close(false);
  }

  protected openAdd(): void {
    this.open(null);
  }

  protected edit(n: TrackingNumber): void {
    this.open(n);
  }

  private open(n: TrackingNumber | null): void {
    this.editing.set(n);
    this.tried.set(false);
    this.error.set('');
    this.form.setValue({ number: n?.number ?? '', note: n?.note ?? '' });
    this.formOpen.set(true);
    afterNextRender(() => this.numberInput()?.nativeElement.focus(), { injector: this.injector });
  }

  protected cancel(): void {
    this.close(true);
  }

  private close(refocus: boolean): void {
    const was = this.editing();
    this.formOpen.set(false);
    this.editing.set(null);
    this.tried.set(false);
    this.error.set('');
    this.form.reset();
    if (refocus) this.focusAfter(was?.id ?? '');
  }

  /** Focus goes back to the row's 編輯, or to the header's add button. */
  private focusAfter(id: string): void {
    afterNextRender(
      () => {
        const root = this.el.nativeElement;
        const row = id
          ? root.querySelector<HTMLElement>(`[data-tracking="${id}"] [data-act="edit"]`)
          : null;
        (row ?? root.querySelector<HTMLElement>('[data-act="add"]'))?.focus();
      },
      { injector: this.injector },
    );
  }

  protected async save(): Promise<void> {
    if (this.busy()) return;
    this.tried.set(true);
    const raw = this.form.getRawValue();
    const number = raw.number.trim();
    if (!number) return;
    const note = raw.note.trim();
    const editing = this.editing();
    const target = this.target();
    const epoch = this.epoch;
    this.error.set('');
    this.busy.set(true);
    try {
      const res = editing
        ? await this.manager.updateTrackingNumber(editing.id, number, note)
        : await this.manager.addTrackingNumber({ target, number, note });
      if (epoch !== this.epoch) return;
      this.changed.emit(res.trackingNumbers);
      this.close(true);
    } catch (err) {
      if (epoch === this.epoch) this.error.set(orderErrorMessage(err));
    } finally {
      if (epoch === this.epoch) this.busy.set(false);
    }
  }

  protected remove(n: TrackingNumber): void {
    if (this.busy()) return;
    const epoch = this.epoch;
    const ref = this.dialog.open(UiConfirmDialog, {
      data: {
        title: '刪除這個追蹤號碼？',
        body: `「${n.number}」會被刪掉，不能復原。`,
        action: '刪除',
        run: async () => {
          let list: TrackingNumber[];
          try {
            list = (await this.manager.deleteTrackingNumber(n.id)).trackingNumbers;
          } catch (err) {
            throw new Error(orderErrorMessage(err), { cause: err });
          }
          if (epoch !== this.epoch) return;
          if (this.editing()?.id === n.id) this.close(false);
          this.changed.emit(list);
        },
      },
    });
    ref.closed.subscribe((done) => {
      if (done && epoch === this.epoch) this.focusAfter('');
    });
  }
}
