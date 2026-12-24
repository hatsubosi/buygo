import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { OrderItemStatus as S } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { canEnd, canStart, type MoveStop, STATUS_LABELS, toOptions } from './progress.store';

/**
 * Which goods to move and to where, picked on the route itself (整批推進 and
 * the panel of one spec). A stop that holds goods is pressed to make it the
 * start; the row under the route says what they become: the later statuses,
 * then 失敗. A later stop with no goods can also be pressed as the end. The
 * sentence between the two says what will be done. It holds no state: the
 * page owns `from` and `to` and decides what a new start is moved to.
 */
@Component({
  selector: 'app-move-pick',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div
      class="rail"
      role="group"
      aria-label="選起點與終點"
      [style.grid-template-columns]="columns()"
    >
      @for (m of marks(); track m.status) {
        <button
          type="button"
          [class.from]="m.status === from()"
          [class.to]="m.status === to()"
          [class.has]="m.start"
          [class.lit]="m.lit"
          [disabled]="m.off"
          [attr.aria-pressed]="m.status === from() ? 'true' : null"
          [attr.aria-label]="m.name"
          [attr.data-status]="m.status"
          (click)="press(m)"
        >
          <!-- The count is drawn by CSS: as text it would not match the button's name (WCAG 2.5.3). -->
          <b aria-hidden="true" [attr.data-count]="m.count"></b>{{ m.label }}
        </button>
      }
    </div>
    <p class="say" [class.ask]="!moving()" aria-live="polite" data-testid="move-say">
      @if (note()) {
        {{ note() }}
      } @else if (from() === none) {
        先點有貨的那個狀態
      } @else if (to() === none) {
        {{ fromLabel() }}的貨要到「訂單」裡交給人，這裡只能改成失敗
      } @else {
        把 <b>{{ fromLabel() }}</b> 的 {{ moved() }} 件，改成
        <b [class.bad]="to() === failed">{{ toLabel() }}</b>
      }
    </p>
    @if (from() !== none) {
      <div class="alt">
        <span class="lab">改成</span>
        <div class="seg" role="group" aria-label="改成哪個狀態">
          @for (o of tos(); track o.status) {
            <button
              type="button"
              [class.bad]="o.status === failed"
              [attr.aria-pressed]="o.status === to()"
              [attr.data-to]="o.status"
              [disabled]="disabled()"
              (click)="toPicked.emit(o.status)"
            >
              {{ o.label }}
            </button>
          }
        </div>
      </div>
    }
  `,
  styleUrl: './move-pick.css',
})
export class MovePickComponent {
  /** Every stop of the route with the goods in it (`moveStops`). */
  readonly stops = input.required<readonly MoveStop[]>();
  /** The start, UNSPECIFIED before one is picked. */
  readonly from = input.required<S>();
  /** What the goods become, UNSPECIFIED while nothing is chosen. */
  readonly to = input.required<S>();
  /** How many goods the sentence speaks of. */
  readonly moved = input(0);
  /** Nothing can be picked (archived, or nothing to move). */
  readonly disabled = input(false);
  /** Said in place of the sentence (目前沒有可以推進的商品). */
  readonly note = input('');
  /** Leaves 失敗 out: a bundle fails as a whole, from its own card. */
  readonly noFail = input(false);
  readonly fromPicked = output<S>();
  readonly toPicked = output<S>();

  protected readonly none = S.UNSPECIFIED;
  protected readonly failed = S.FAILED;

  protected readonly columns = computed(() => `repeat(${this.stops().length}, minmax(0, 1fr))`);
  protected readonly fromLabel = computed(() => STATUS_LABELS[this.from()]);
  protected readonly toLabel = computed(() => STATUS_LABELS[this.to()]);
  protected readonly tos = computed(() =>
    this.from() === S.UNSPECIFIED
      ? []
      : toOptions(this.from()).filter((o) => !this.noFail() || o.status !== S.FAILED),
  );
  /** A whole move is on screen: the sentence is the heavy one. */
  protected readonly moving = computed(
    () => !this.note() && this.from() !== S.UNSPECIFIED && this.to() !== S.UNSPECIFIED,
  );
  protected readonly marks = computed(() => {
    const from = this.from();
    const to = this.to();
    const off = this.disabled();
    return this.stops().map((stop) => {
      const isFrom = stop.status === from;
      const start = !off && canStart(stop) && !isFrom;
      // A later stop that holds goods is pressed to start from it instead.
      const end = !off && canEnd(stop, from) && stop.count === 0 && stop.status !== to;
      const role = isFrom
        ? '起點：'
        : stop.status === to
          ? '終點：'
          : start
            ? '改成起點：'
            : end
              ? '改成終點：'
              : '';
      return {
        ...stop,
        start,
        end,
        /** Nothing to press: the start and the end stay lit, and pressing them changes nothing. */
        off: !start && !end && !isFrom && stop.status !== to,
        /** The line that leads here is part of this move. */
        lit: to !== S.FAILED && to !== S.UNSPECIFIED && stop.status > from && stop.status <= to,
        name: `${role}${stop.label}，${stop.count} 件`,
      };
    });
  });

  protected press(m: { status: S; start: boolean; end: boolean }): void {
    if (m.start) this.fromPicked.emit(m.status);
    else if (m.end) this.toPicked.emit(m.status);
  }
}
