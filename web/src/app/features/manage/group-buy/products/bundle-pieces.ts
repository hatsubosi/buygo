import {
  afterNextRender,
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
} from '@angular/core';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { ReactiveFormsModule, type AbstractControl } from '@angular/forms';

import {
  RoundingMethod,
  type PastBundle,
  type Rounding,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { formatPrice, formatTwd } from '../../../../core/groupbuy/money-format';
import { convertPrice, type RoundMode } from '../../../../core/groupbuy/price-convert';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiField, UiInput } from '../../../../shared/ui/field/field';
import { parsePrice } from '../../../../shared/utils/amount';
import { formatDate } from '../../../../shared/utils/local-time';
import { averageFill, pasteFill, sumCheck } from './bundle-fill';
import {
  BUNDLE_LIMITS,
  pieceGroup,
  productFieldError,
  type ProductForm,
  type SpecGroup,
} from './product-form';

const ROUND_MODES: Partial<Record<RoundingMethod, RoundMode>> = {
  [RoundingMethod.FLOOR]: 'floor',
  [RoundingMethod.CEIL]: 'ceil',
  [RoundingMethod.ROUND]: 'round',
};

export const PIECES_FIXED = '已經開過套，不能增減子項目或改每套幾個';
export const SUM_MUST_MATCH = '合計必須等於一套的價格才能儲存';

interface Row {
  group: SpecGroup;
  subtotal: string;
  twd: string;
}

/**
 * A bundle product's sub-items in the product editor: name, how many per
 * bundle, the price of one, what they come to, the estimated price in TWD, and
 * the line that says whether they add up to the price of one bundle. The three
 * quick fills write into the form and save nothing. Once a bundle was opened
 * (`opened`) the list and the counts are fixed (BD-04).
 */
@Component({
  selector: 'app-bundle-pieces',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiButton, UiField, UiInput],
  template: `
    <section class="pieces" aria-labelledby="pieces-title">
      <h4 id="pieces-title">子項目</h4>
      @if (opened()) {
        <p class="muted" id="pieces-fixed">{{ fixed }}</p>
      }

      <div class="fills" role="group" aria-label="快速填">
        <button uiButton="secondary" size="small" type="button" (click)="average()">
          全部平均
        </button>
        @if (!opened() && loadPast()) {
          <button
            uiButton="secondary"
            size="small"
            type="button"
            [submitting]="reading()"
            (click)="readPast()"
          >
            從上次的同名套組帶入
          </button>
        }
        <button
          uiButton="secondary"
          size="small"
          type="button"
          [attr.aria-expanded]="pasting()"
          (click)="pasting.set(!pasting())"
        >
          貼上一串數字
        </button>
      </div>
      @if (pasting()) {
        <div class="paste">
          <ui-field label="貼上價格" hint="依子項目的順序填入每個的價格。">
            <textarea uiInput rows="3" data-testid="paste-text" #paste></textarea>
          </ui-field>
          <button uiButton="secondary" size="small" type="button" (click)="applyPaste(paste.value)">
            填入
          </button>
        </div>
      }
      @if (choices(); as list) {
        <ul class="past" aria-label="要帶入哪一次">
          @for (p of list; track p.productId) {
            <li>
              <button uiButton="secondary" size="small" type="button" (click)="apply(p)">
                {{ p.groupBuyTitle }}・{{ dateOf(p) }}
              </button>
            </li>
          }
        </ul>
      }
      <p class="note" role="status" data-testid="fill-note">{{ note() }}</p>

      <ol class="list" [formGroup]="form()">
        <ng-container formArrayName="specs">
          @for (r of rows(); track r.group; let i = $index) {
            <li class="piece" [formGroupName]="i" data-testid="piece-row">
              <ui-field
                class="name"
                label="子項目名稱"
                [error]="err(r.group.controls.name, '子項目名稱')"
              >
                <input uiInput formControlName="name" maxlength="50" />
              </ui-field>
              @if (opened()) {
                <!-- Without uiInput, which would replace aria-describedby with its field's own. -->
                <ui-field label="每套幾個">
                  <input
                    class="ui-input"
                    type="number"
                    formControlName="bundleQuantity"
                    readonly
                    aria-describedby="pieces-fixed"
                  />
                </ui-field>
              } @else {
                <ui-field
                  label="每套幾個"
                  [error]="err(r.group.controls.bundleQuantity, '每套幾個')"
                >
                  <input
                    uiInput
                    type="number"
                    min="1"
                    step="1"
                    inputmode="numeric"
                    formControlName="bundleQuantity"
                  />
                </ui-field>
              }
              <ui-field
                [label]="'每個的價格（' + currency() + '）'"
                [error]="err(r.group.controls.priceOriginal, '價格')"
              >
                <input
                  uiInput
                  inputmode="decimal"
                  formControlName="priceOriginal"
                  autocomplete="off"
                />
              </ui-field>
              <ui-field
                label="每人限購"
                optional
                [error]="err(r.group.controls.perPersonLimit, '每人限購')"
              >
                <input
                  uiInput
                  type="number"
                  min="1"
                  step="1"
                  inputmode="numeric"
                  formControlName="perPersonLimit"
                />
              </ui-field>
              <p class="figures">
                <span data-testid="piece-subtotal">小計 {{ r.subtotal }}</span>
                <span data-testid="piece-twd">台幣單價（估計） {{ r.twd }}</span>
              </p>
              @if (!opened()) {
                <span class="end">
                  <button
                    uiButton="text-danger"
                    size="small"
                    type="button"
                    [attr.aria-label]="
                      '移除子項目：' + (r.group.controls.name.value || '第 ' + (i + 1) + ' 個')
                    "
                    (click)="remove(i)"
                  >
                    移除
                  </button>
                </span>
              }
            </li>
          }
        </ng-container>
      </ol>
      @if (form().controls.specs.errors?.['duplicate']) {
        <p class="error" role="alert">子項目名稱不能重複</p>
      }
      @if (!opened()) {
        <div>
          <button uiButton="secondary" size="small" type="button" (click)="add()">
            新增子項目
          </button>
        </div>
      }
      <p class="sum" [class.short]="!sum().equal" data-testid="piece-sum" aria-live="polite">
        {{ sum().text }}
      </p>
    </section>
  `,
  styles: `
    .pieces {
      display: flex;
      flex-direction: column;
      gap: 10px;
      margin-top: 8px;
    }
    h4 {
      margin: 0;
      font-size: 16px;
      font-weight: 900;
    }
    p {
      margin: 0;
    }
    .fills {
      display: flex;
      flex-wrap: wrap;
      gap: 8px;
    }
    .paste {
      display: grid;
      justify-items: start;
      gap: 8px;
    }
    .paste ui-field {
      justify-self: stretch;
    }
    .past {
      display: flex;
      flex-wrap: wrap;
      gap: 8px;
      margin: 0;
      padding: 0;
      list-style: none;
    }
    .note:empty {
      display: none;
    }
    .note,
    .muted {
      color: var(--text-muted);
      font-size: 13px;
    }
    .list {
      margin: 0;
      padding: 0;
      border: 1px solid var(--line);
      border-radius: var(--radius-input);
      list-style: none;
    }
    .piece {
      display: grid;
      /* Each column holds its label on one line, so the inputs stay level. */
      grid-template-columns: minmax(0, 1fr) 80px 140px 130px;
      align-items: start;
      gap: 8px 10px;
      padding: 12px;
    }
    .piece + .piece {
      border-top: 1px solid var(--line);
    }
    .figures {
      grid-column: 1 / 4;
      display: flex;
      flex-wrap: wrap;
      gap: 4px 16px;
      color: var(--text-muted);
      font-size: 13px;
    }
    .end {
      justify-self: end;
    }
    .sum {
      position: sticky;
      bottom: 0;
      padding: 8px 0;
      border-top: 1.5px solid var(--edge);
      background: var(--surface);
      font-weight: 700;
    }
    .sum.short {
      color: var(--danger);
    }
    .error {
      color: var(--danger);
      font-size: 13px;
    }
    @media (max-width: 767px) {
      .piece {
        grid-template-columns: 1fr 1fr;
      }
      .name,
      .figures {
        grid-column: 1 / -1;
      }
    }
  `,
})
export class BundlePiecesComponent {
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);

  readonly form = input.required<ProductForm>();
  readonly currency = input.required<string>();
  /** The group buy's quoted rate and rounding, for the estimate in TWD. */
  readonly rate = input('');
  readonly rounding = input<Rounding>();
  readonly opened = input(false);
  /** The bundle products of this name in the caller's other group buys (ListPastBundles). */
  readonly loadPast = input<(name: string) => Promise<PastBundle[]>>();
  /** A button changed the form (typing tells the dialog by itself). */
  readonly edited = output<void>();

  protected readonly fixed = PIECES_FIXED;
  protected readonly pasting = signal(false);
  protected readonly reading = signal(false);
  protected readonly note = signal('');
  protected readonly choices = signal<PastBundle[] | null>(null);

  private readonly value = signal(0);

  constructor() {
    // The form is not a signal: each change bumps `value`, which the figures read.
    effect((onCleanup) => {
      const form = this.form();
      const sub = form.valueChanges.subscribe(() => this.value.update((v) => v + 1));
      untracked(() => this.value.update((v) => v + 1));
      onCleanup(() => sub.unsubscribe());
    });
  }

  readonly sum = computed(() => {
    this.value();
    const v = this.form().getRawValue();
    return sumCheck(
      v.priceOriginal,
      this.currency(),
      v.specs.map((s) => ({ price: s.priceOriginal, quantity: Number(s.bundleQuantity) })),
    );
  });

  protected readonly rows = computed<Row[]>(() => {
    this.value();
    const form = this.form();
    const v = form.getRawValue();
    const own = ROUND_MODES[v.roundingMethod];
    const mode = own ?? ROUND_MODES[this.rounding()?.method ?? RoundingMethod.UNSPECIFIED];
    const digit = own ? v.roundingDigit : (this.rounding()?.digit ?? 0);
    const rate = v.exchangeRate.trim() || this.rate();
    const currency = this.currency();
    return form.controls.specs.controls.map((group) => {
      const price = parsePrice(group.controls.priceOriginal.value);
      const count = Number(group.controls.bundleQuantity.value);
      const twd = price !== null && mode ? convertPrice(price, rate, mode, digit) : null;
      return {
        group,
        subtotal:
          price !== null && Number.isInteger(count) && count > 0
            ? formatPrice(currency, times(price, count))
            : '—',
        twd: twd === null ? '—' : formatTwd(twd),
      };
    });
  });

  protected err(control: AbstractControl, label: string): string {
    return control.touched || control.dirty ? productFieldError(control, label) : '';
  }

  protected add(): void {
    const specs = this.form().controls.specs;
    if (specs.length >= BUNDLE_LIMITS.pieces) return;
    specs.push(pieceGroup({ name: '' }));
    specs.markAsDirty();
    this.edited.emit();
    afterNextRender(
      () => {
        const names = this.host.nativeElement.querySelectorAll<HTMLInputElement>('.name input');
        names[names.length - 1]?.focus();
      },
      { injector: this.injector },
    );
  }

  protected remove(index: number): void {
    const specs = this.form().controls.specs;
    specs.removeAt(index);
    specs.markAsDirty();
    this.edited.emit();
  }

  protected average(): void {
    const form = this.form();
    const counts = form.controls.specs.controls.map((g) => Number(g.controls.bundleQuantity.value));
    const prices = averageFill(form.controls.priceOriginal.value, this.currency(), counts);
    if (!prices) {
      this.note.set('先填好一套的價格與每套幾個，才能平均');
      return;
    }
    this.fill(prices);
  }

  protected applyPaste(text: string): void {
    const result = pasteFill(text, this.form().controls.specs.length);
    if ('error' in result) this.note.set(result.error);
    else this.fill(result.prices);
  }

  private fill(prices: readonly string[]): void {
    this.form().controls.specs.controls.forEach((g, i) => {
      g.controls.priceOriginal.setValue(prices[i]);
      g.controls.priceOriginal.markAsDirty();
    });
    this.note.set('已填入價格，儲存後才生效');
    this.edited.emit();
  }

  protected async readPast(): Promise<void> {
    const load = this.loadPast();
    const name = this.form().controls.name.value.trim();
    this.choices.set(null);
    if (!load || this.reading()) return;
    if (!name) {
      this.note.set('請先填商品名稱');
      return;
    }
    this.note.set('');
    this.reading.set(true);
    try {
      const found = await load(name);
      if (found.length === 0) this.note.set('沒有找到同名的套組');
      else if (found.length === 1) this.apply(found[0]);
      else this.choices.set(found);
    } catch {
      this.note.set('讀取以前的套組失敗，請再試一次');
    } finally {
      this.reading.set(false);
    }
  }

  protected dateOf(p: PastBundle): string {
    return p.createdAt ? formatDate(timestampDate(p.createdAt)) : '';
  }

  /**
   * Names and counts always; the prices only when they are in this group buy's
   * currency. A sub-item with a name already in the form keeps its ID.
   */
  protected apply(past: PastBundle): void {
    const form = this.form();
    const specs = form.controls.specs;
    const same = past.sourceCurrency === this.currency();
    const have = new Map(
      specs.controls.map((g) => [g.controls.name.value.trim(), g.getRawValue()]),
    );
    specs.clear();
    for (const piece of past.pieces) {
      const old = have.get(piece.name.trim());
      specs.push(
        pieceGroup({
          ...old,
          name: piece.name,
          bundleQuantity: piece.bundleQuantity,
          priceOriginal: same ? piece.priceOriginal : (old?.priceOriginal ?? ''),
        }),
      );
    }
    if (same) form.controls.priceOriginal.setValue(past.priceOriginal);
    specs.markAsDirty();
    this.choices.set(null);
    this.note.set(same ? '已帶入，儲存後才生效' : '幣別不同，沒有帶入價格');
    this.edited.emit();
  }
}

/** A price times a whole count, exactly: ("1.5", 3) is "4.5". */
function times(price: string, count: number): string {
  const [int, frac = ''] = price.split('.');
  const cents = BigInt(int + frac.padEnd(2, '0')) * BigInt(count);
  const rest = (cents % 100n).toString().padStart(2, '0').replace(/0+$/, '');
  return rest ? `${cents / 100n}.${rest}` : `${cents / 100n}`;
}
