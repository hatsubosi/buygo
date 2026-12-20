import {
  ChangeDetectionStrategy,
  ChangeDetectorRef,
  Component,
  ElementRef,
  inject,
  Injector,
  input,
  afterNextRender,
} from '@angular/core';
import { takeUntilDestroyed, toObservable } from '@angular/core/rxjs-interop';
import { FormArray, FormControl, ReactiveFormsModule } from '@angular/forms';
import { switchMap } from 'rxjs';
import {
  ContactPlatform,
  OrganizerContactVisibility,
} from '../../../core/api/gen/buygo/v1/common_pb';
import { AuthService } from '../../../core/auth/auth.service';
import { UiButton } from '../../../shared/ui/button/button';
import { UiChoice } from '../../../shared/ui/choice/choice';
import { UiField, UiInput } from '../../../shared/ui/field/field';
import { CONTACT_PLATFORMS } from '../../groupbuy/checkout';
import {
  CONTACT_LIMITS,
  contactError,
  contactGroup,
  type ContactGroup,
} from './organizer-contacts-form';

/**
 * 主辦人聯絡方式 of a settings page (GB-23, EV-05), shared by group buys
 * and events: up to five rows and who sees them. The page names it (a row
 * that folds, with this as its content).
 */
@Component({
  selector: 'app-organizer-contacts-block',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiButton, UiChoice, UiField, UiInput],
  host: { role: 'group', 'aria-label': '主辦人聯絡方式' },
  template: `
    <p class="hint">成員要找你的時候看得到。沒填的話，成員只會看到主辦人的名字。</p>
    @for (g of rows().controls; track g; let i = $index) {
      <fieldset class="row" data-testid="contact-row">
        <legend class="sr-only">聯絡方式 {{ i + 1 }}</legend>
        <ui-field label="稱呼" [error]="error(g.controls.label, '稱呼')">
          <input
            uiInput
            [formControl]="g.controls.label"
            [maxlength]="limits.label"
            autocomplete="off"
          />
        </ui-field>
        <ui-field label="平台" [error]="error(g.controls.platform, '平台')">
          <select uiInput [formControl]="g.controls.platform">
            <option [ngValue]="unspecified">請選擇</option>
            @for (p of platforms; track p.value) {
              <option [ngValue]="p.value">{{ p.label }}</option>
            }
          </select>
        </ui-field>
        <ui-field label="帳號" [error]="error(g.controls.handle, '帳號')">
          <input
            uiInput
            [formControl]="g.controls.handle"
            [maxlength]="limits.handle"
            autocomplete="off"
          />
        </ui-field>
        <button
          uiButton="text-danger"
          type="button"
          class="remove"
          [attr.aria-label]="'移除聯絡方式 ' + (i + 1)"
          (click)="remove(g)"
        >
          移除
        </button>
      </fieldset>
    }
    <div class="add">
      <button
        uiButton="secondary"
        type="button"
        [disabled]="rows().length >= limits.max"
        (click)="add()"
      >
        新增聯絡方式
      </button>
      <span class="muted">最多 {{ limits.max }} 個</span>
    </div>
    @if (rows().length > 0) {
      <div class="audience">
        <span aria-hidden="true">聯絡方式誰看得到</span>
        <div class="ui-rows" role="radiogroup" aria-label="聯絡方式誰看得到">
          <ui-choice
            ><input type="radio" [formControl]="visibility()" [value]="Visibility.PARTICIPANTS" />{{
              participantsLabel()
            }}</ui-choice
          >
          <ui-choice
            ><input type="radio" [formControl]="visibility()" [value]="Visibility.EVERYONE" />所有人
            <span class="muted">（看得到這一頁的人都看得到）</span></ui-choice
          >
        </div>
      </div>
    }
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      gap: 14px;
    }
    .muted {
      color: var(--text-muted);
      font-size: 13px;
      font-weight: 400;
    }
    .hint {
      margin: 0;
      color: var(--text-muted);
      font-size: 13px;
      line-height: 1.6;
    }
    /* One contact per row, a line between them; on a phone 稱呼 and 平台 share a line. */
    .row {
      display: grid;
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) auto;
      align-items: start;
      gap: 10px;
      margin: 0;
      padding: 14px 0 0;
      border: 0;
      border-top: 1px solid var(--line);
    }
    .row:first-of-type {
      padding-top: 0;
      border-top: 0;
    }
    .row > :nth-child(3) {
      grid-column: 2 / -1;
    }
    .row > :nth-child(4) {
      grid-column: 1 / 3;
    }
    .remove {
      margin-top: 26px;
    }
    .add {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 8px 12px;
    }
    .audience {
      display: grid;
      gap: 6px;
    }
    .audience > span {
      font-size: 14px;
      font-weight: 700;
    }
    @media (min-width: 900px) {
      .row {
        grid-template-columns: minmax(0, 1fr) 150px minmax(0, 1.4fr) auto;
      }
      .row > :nth-child(3),
      .row > :nth-child(4) {
        grid-column: auto;
      }
    }
  `,
})
export class OrganizerContactsBlockComponent {
  readonly rows = input.required<FormArray<ContactGroup>>();
  readonly visibility = input.required<FormControl<OrganizerContactVisibility>>();
  /** The words for the default audience: 已下單的人 / 已報名的人. */
  readonly participantsLabel = input.required<string>();

  private readonly auth = inject(AuthService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);

  protected readonly limits = CONTACT_LIMITS;
  protected readonly platforms = CONTACT_PLATFORMS;
  protected readonly unspecified = ContactPlatform.UNSPECIFIED;
  protected readonly Visibility = OrganizerContactVisibility;
  protected readonly error = contactError;

  constructor() {
    // Touching or changing a row from the page (a failed save touches them
    // all) must redraw the errors.
    const cdr = inject(ChangeDetectorRef);
    toObservable(this.rows)
      .pipe(
        switchMap((rows) => rows.events),
        takeUntilDestroyed(),
      )
      .subscribe(() => cdr.markForCheck());
  }

  protected add(): void {
    const rows = this.rows();
    if (rows.length >= CONTACT_LIMITS.max) return;
    const name = (this.auth.user()?.displayName ?? '').trim().slice(0, CONTACT_LIMITS.label);
    rows.push(contactGroup(name));
    rows.markAsDirty();
    // On to the platform: the name is already there.
    this.focus('[data-testid="contact-row"] select', true);
  }

  protected remove(row: ContactGroup): void {
    const rows = this.rows();
    rows.removeAt(rows.controls.indexOf(row));
    rows.markAsDirty();
    // The button that had focus is gone.
    this.focus('.add button');
  }

  private focus(selector: string, last = false): void {
    afterNextRender(
      () => {
        const found = this.host.nativeElement.querySelectorAll<HTMLElement>(selector);
        found[last ? found.length - 1 : 0]?.focus();
      },
      { injector: this.injector },
    );
  }
}
