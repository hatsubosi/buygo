import { DIALOG_DATA } from '@angular/cdk/dialog';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  linkedSignal,
  signal,
} from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import type { MessageInitShape } from '@bufbuild/protobuf';

import { ContactPlatform, type UserRef } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  type Bundle,
  type BundleShare,
  type MoveBundleItemRequestSchema,
  OrderItemStatus as S,
  type PreviewBundleChangeRequestSchema,
  type PreviewBundleChangeResponse,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { outcomeUnknown } from '../../../../core/groupbuy/order-error';
import { UiButton } from '../../../../shared/ui/button/button';
import {
  UiContactFields,
  type UiContactField,
} from '../../../../shared/ui/contact-fields/contact-fields';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiStepper } from '../../../../shared/ui/stepper/stepper';
import { CONTACT_PLATFORMS, contactErrors } from '../../../groupbuy/checkout';
import {
  type BundleData,
  hasUnsettled,
  moveRequest,
  moveText,
  pieceName,
  shareStaysText,
} from './bundle-view';
import { ChangeFlow } from './change-flow';
import { FindUserComponent, type PickedUser } from './find-user';
import { FlowStatusComponent } from './flow-status';

export interface MoveDialogData {
  bundleId: string;
  number: number;
  /** The claim or fallen line to move. */
  orderItemId: string;
  read: () => Promise<BundleData>;
  lookupUser: (id: string) => Promise<UserRef | undefined>;
  preview: (
    req: MessageInitShape<typeof PreviewBundleChangeRequestSchema>,
  ) => Promise<PreviewBundleChangeResponse>;
  move: (req: MessageInitShape<typeof MoveBundleItemRequestSchema>) => Promise<unknown>;
}

interface Line {
  bundle: Bundle;
  share: BundleShare;
  piece: string;
}

interface Drawn {
  data: BundleData;
  /** Absent once the line cannot be moved any more. */
  line?: Line;
  to?: PickedUser;
  quantity: number;
  preview?: PreviewBundleChangeResponse;
}

const GONE = '這一筆已經不能移了，請關閉後再看一次清單。';
const MAYBE_MOVED = '這一筆已經變了，可能已經移過。請關閉後到清單確認。';

/** 移給別人: a claim or fallen line of a settled bundle, to the owner unless told otherwise. */
@Component({
  selector: 'app-move-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    FindUserComponent,
    FlowStatusComponent,
    ReactiveFormsModule,
    UiButton,
    UiContactFields,
    UiDialogCancel,
    UiDialogFrame,
    UiStepper,
  ],
  template: `
    <ui-dialog-frame [title]="'第 ' + data.number + ' 套：移給別人'" [error]="flow.error()">
      <div class="body">
        <app-flow-status [flow]="flow" [numbers]="numbers" (retry)="flow.load()" />
        @if (stale()) {
          <p>{{ maybeMoved }}</p>
        } @else {
          <!-- Outside the read below, so that a re-read keeps what was typed. -->
          @if (line(); as line) {
            <p>
              「{{ line.share.person?.displayName }}」的 {{ line.piece }} ×{{ line.share.quantity }}
            </p>
            <app-find-user
              label="移給誰（使用者 ID，不填就是主人）"
              emptyAllowed
              [lookup]="data.lookupUser"
              (picked)="pick($event)"
              (edited)="edit($event)"
            />
          }
        }
        @if (!stale() && !edited() && flow.drawn(); as d) {
          @if (d.line; as line) {
            @if (line.share.quantity > 1) {
              <ui-stepper
                label="移幾個"
                [value]="d.quantity"
                [min]="1"
                [max]="line.share.quantity"
                (valueChange)="setQuantity($event)"
              />
            }
            @if (d.preview; as preview) {
              <p data-testid="change-text">{{ text() }}</p>
              @if (warning(); as w) {
                <p data-testid="share-warning">{{ w }}</p>
              }
              @if (!preview.receiverHasOrder) {
                <p class="muted">「{{ d.to?.name }}」還沒有訂單，請填聯絡方式。</p>
                <ui-contact-fields
                  [group]="contact"
                  [platforms]="platforms"
                  [errorOf]="contactError"
                />
              }
            } @else {
              <p>這一筆已經是主人的，請先查詢要移給誰。</p>
            }
          } @else {
            <p>{{ gone }}</p>
          }
        }
      </div>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        @if (!stale()) {
          <button
            uiButton="primary"
            type="button"
            [submitting]="flow.sending()"
            [disabled]="edited() || !flow.ready() || !flow.drawn()?.preview"
            (click)="confirm()"
          >
            移過去
          </button>
        }
      </ng-container>
    </ui-dialog-frame>
  `,
  styleUrl: './dialog.css',
})
export class MoveDialogComponent {
  private readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<MoveDialogData>(DIALOG_DATA);

  protected readonly gone = GONE;
  protected readonly maybeMoved = MAYBE_MOVED;
  protected readonly numbers = new Map([[this.data.bundleId, this.data.number]]);
  protected readonly platforms = CONTACT_PLATFORMS;
  protected readonly contact = new FormGroup({
    platform: new FormControl(ContactPlatform.UNSPECIFIED, { nonNullable: true }),
    handle: new FormControl('', { nonNullable: true }),
    note: new FormControl('', { nonNullable: true }),
  });
  private readonly tried = signal(false);
  /** A lost answer and a line that changed: offering it again could move twice. */
  protected readonly stale = signal(false);

  /** The ID field holds text that was not looked up. */
  protected readonly edited = signal(false);

  private target: PickedUser | null = null;
  private quantity: number | null = null;

  protected readonly flow = new ChangeFlow<Drawn>({
    read: () => this.read(),
    notFoundIsChange: true,
  });

  constructor() {
    void this.flow.load();
  }

  /** The line as last read; it stays on screen while the next read is out. */
  protected readonly line = linkedSignal<Drawn | null, Drawn['line']>({
    source: () => this.flow.drawn(),
    computation: (drawn, previous) => (drawn ? drawn.line : previous?.value),
  });

  protected readonly text = computed(() => {
    const d = this.flow.drawn();
    if (!d?.line || !d.preview || !d.to) return '';
    return moveText({
      from: d.line.share.person?.displayName ?? '',
      to: d.to.name,
      piece: d.line.piece,
      quantity: d.quantity,
      giverAmount: d.preview.giverAmount,
      receiverAmount: d.preview.receiverAmount,
      priced: d.line.share.amount !== undefined,
      fallen: d.line.share.fallback,
    });
  });

  protected readonly warning = computed(() => {
    const d = this.flow.drawn();
    if (!d?.line || !d.preview?.hasConfirmedShare) return '';
    return shareStaysText(d.line.share.person?.displayName ?? '', hasUnsettled(d.data.bundles));
  });

  protected readonly contactError = (field: UiContactField): string =>
    this.tried() ? (contactErrors(this.contact.getRawValue())[field] ?? '') : '';

  protected pick(user: PickedUser): void {
    this.target = user;
    this.edited.set(false);
    void this.flow.reload();
  }

  /** An emptied field means the owner, as its label says; other text waits for 查詢. */
  protected edit(typed: string): void {
    this.edited.set(!!typed);
    if (typed) return;
    this.target = null;
    void this.flow.reload();
  }

  protected setQuantity(quantity: number): void {
    this.quantity = quantity;
    void this.flow.reload();
  }

  private async read(): Promise<Drawn> {
    const data = await this.data.read();
    const bundle = data.bundles.find((b) => b.id === this.data.bundleId);
    const piece = bundle?.pieces.find((p) =>
      p.shares.some((s) => s.orderItemId === this.data.orderItemId),
    );
    const share = piece?.shares.find((s) => s.orderItemId === this.data.orderItemId);
    const movable =
      bundle &&
      piece &&
      share &&
      !!bundle.settledAt &&
      !bundle.orderedAt &&
      !bundle.failedAt &&
      share.status === S.UNORDERED;
    if (!movable) return { data, quantity: 0 };
    const product = data.products.find((p) => p.id === bundle.productId);
    const line = { bundle, share, piece: pieceName(product, piece.specId) };
    const owner = bundle.owner;
    const to =
      this.target ??
      (owner && owner.userId !== share.person?.userId
        ? { id: owner.userId, name: owner.displayName }
        : undefined);
    const quantity = Math.min(this.quantity ?? share.quantity, share.quantity);
    if (!to) return { data, line, quantity };
    const preview = await this.data.preview({
      change: { case: 'moveOrderItemId', value: this.data.orderItemId },
      quantity,
      userId: to.id,
    });
    return { data, line, to, quantity, preview };
  }

  protected async confirm(): Promise<void> {
    const drawn = this.flow.drawn();
    const preview = drawn?.preview;
    const to = drawn?.to;
    if (!drawn?.line || !preview || !to) return;
    if (!preview.receiverHasOrder) {
      this.tried.set(true);
      if (Object.keys(contactErrors(this.contact.getRawValue())).length) return;
    }
    const had = drawn.line.share.quantity;
    const warned = !!this.warning();
    const contact = this.contact.getRawValue();
    let lost = false;
    this.ref.submitting.set(true);
    const sent = await this.flow.send(async () => {
      try {
        await this.data.move(
          moveRequest(this.data.orderItemId, drawn.quantity, to.id, preview, contact, warned),
        );
      } catch (err) {
        lost = outcomeUnknown(err);
        throw err;
      }
    });
    this.ref.submitting.set(false);
    if (sent) this.ref.close(true);
    else if (lost && this.flow.drawn()?.line?.share.quantity !== had) {
      this.stale.set(true);
      this.flow.notice.set('');
    }
  }
}
