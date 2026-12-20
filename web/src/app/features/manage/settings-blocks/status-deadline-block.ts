import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { LifecycleStatus } from '../../../core/api/gen/buygo/v1/common_pb';
import { UiButton } from '../../../shared/ui/button/button';
import { UiField, UiInput } from '../../../shared/ui/field/field';
import { UiSegmented, type UiSegment } from '../../../shared/ui/segmented/segmented';
import { UiTag } from '../../../shared/ui/tag/tag';

export type StatusKey = 'draft' | 'open' | 'closed' | 'archived';

export const STATUS: Record<StatusKey, LifecycleStatus> = {
  draft: LifecycleStatus.DRAFT,
  open: LifecycleStatus.OPEN,
  closed: LifecycleStatus.CLOSED,
  archived: LifecycleStatus.ARCHIVED,
};

/** Archiving is not one of them: it has its own block at the foot of the page. */
const STATUS_SEGMENTS: UiSegment<StatusKey>[] = [
  { value: 'draft', label: '草稿' },
  { value: 'open', label: '開放中' },
  { value: 'closed', label: '已截止' },
];

export function statusKey(status: LifecycleStatus | undefined): StatusKey {
  const found = (Object.keys(STATUS) as StatusKey[]).find((k) => STATUS[k] === status);
  return found ?? 'draft';
}

/**
 * The status buttons and the deadline field of a settings page, shared by
 * group buys and events (the sheet and its heading stay with the page;
 * fields projected with `before` go above the buttons, the rest below).
 * While archived the buttons give way to 「已封存」 and the one way out,
 * 還原成已截止 (A-1). Archiving and restoring are the creator's (GB-09,
 * EV-01): a manager sees 已封存 and cannot change the status.
 */
@Component({
  selector: 'app-status-deadline',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiButton, UiField, UiInput, UiSegmented, UiTag],
  template: `
    <ng-content select="[before]" />
    @if (showStatus()) {
      <div class="status">
        <span class="name" aria-hidden="true">狀態</span>
        @if (current() === 'archived') {
          <div class="archived" role="group" aria-label="狀態">
            <ui-tag tone="closed">已封存</ui-tag>
            @if (isCreator()) {
              <button uiButton="secondary" type="button" (click)="pick.emit('closed')">
                還原成已截止
              </button>
            }
          </div>
        } @else {
          <ui-segmented
            label="狀態"
            [stretch]="true"
            [options]="segments"
            [value]="shown()"
            (valueChange)="pick.emit($event)"
          />
        }
      </div>
    }
    <ui-field [label]="deadlineLabel()" [hint]="deadlineHint()" [error]="deadlineError()">
      <input uiInput type="datetime-local" [formControl]="deadline()" />
    </ui-field>
    <ng-content />
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      gap: 12px;
    }
    .status {
      display: grid;
      gap: 6px;
    }
    .name {
      font-size: 14px;
      font-weight: 700;
    }
    .archived {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 10px 14px;
      min-height: 48px;
    }
  `,
})
export class StatusDeadlineBlockComponent {
  /** False on a new page: there is no status to change yet. */
  readonly showStatus = input(true);
  readonly isCreator = input(false);
  /** The stored status. */
  readonly current = input<StatusKey>('draft');
  /** The segment shown: the target while its confirm dialog is open. */
  readonly shown = input<StatusKey>('draft');
  readonly deadline = input.required<FormControl<string>>();
  readonly deadlineLabel = input.required<string>();
  readonly deadlineHint = input('');
  readonly deadlineError = input('');
  /** A segment was pressed; the page asks for confirmation. */
  readonly pick = output<StatusKey | undefined>();

  protected readonly segments = STATUS_SEGMENTS;
}
