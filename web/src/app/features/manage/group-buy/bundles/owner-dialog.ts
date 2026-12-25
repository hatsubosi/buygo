import { DIALOG_DATA } from '@angular/cdk/dialog';
import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  Injector,
  signal,
  viewChild,
} from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import type { MessageInitShape } from '@bufbuild/protobuf';

import { ContactPlatform } from '../../../../core/api/gen/buygo/v1/common_pb';
import type {
  Bundle,
  ChangeBundleOwnerRequestSchema,
  OpenBundleRequestSchema,
  PreviewBundleChangeRequestSchema,
  PreviewBundleChangeResponse,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import type { UserRef } from '../../../../core/api/gen/buygo/v1/common_pb';
import { contactInit } from '../../../../core/groupbuy/order-draft';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiChoice } from '../../../../shared/ui/choice/choice';
import {
  UiContactFields,
  type UiContactField,
} from '../../../../shared/ui/contact-fields/contact-fields';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { CONTACT_PLATFORMS, contactErrors } from '../../../groupbuy/checkout';
import {
  appointText,
  type BundleData,
  changeOwnerRequest,
  changeOwnerText,
  hasUnsettled,
  named,
  otherClaimers,
  ownerName,
  shareStaysText,
} from './bundle-view';
import { ChangeFlow } from './change-flow';
import { FindUserComponent, type PickedUser } from './find-user';
import { FlowStatusComponent } from './flow-status';

let nextId = 0;

export interface OwnerDialogData {
  /** `appoint` opens a new bundle of the product; `change` gives one a new owner. */
  mode: 'appoint' | 'change';
  productId: string;
  /** The bundle to change; '' when appointing. */
  bundleId: string;
  /** The bundle's number, or the next one. */
  number: number;
  /** The bundle to change as the page drew it; its claimers are offered until a read brings another. */
  bundle?: Bundle;
  read: () => Promise<BundleData>;
  lookupUser: (id: string) => Promise<UserRef | undefined>;
  preview: (
    req: MessageInitShape<typeof PreviewBundleChangeRequestSchema>,
  ) => Promise<PreviewBundleChangeResponse>;
  open: (req: MessageInitShape<typeof OpenBundleRequestSchema>) => Promise<unknown>;
  change: (req: MessageInitShape<typeof ChangeBundleOwnerRequestSchema>) => Promise<unknown>;
}

interface Drawn {
  data: BundleData;
  user: PickedUser;
  /** The new bundle's ID when appointing; a retry of the same user reuses it. */
  newId: string;
  bundle?: Bundle;
  /** Absent when the change is already there. */
  preview?: PreviewBundleChangeResponse;
}

/** 開新的一套 and 換主人: who, what it means for both, a contact when needed. */
@Component({
  selector: 'app-owner-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    FindUserComponent,
    FlowStatusComponent,
    ReactiveFormsModule,
    UiButton,
    UiChoice,
    UiContactFields,
    UiDialogCancel,
    UiDialogFrame,
  ],
  template: `
    <ui-dialog-frame [title]="title" [error]="flow.error()">
      <div class="body">
        @if (claimers().length) {
          <div>
            <p [id]="labelId">這一套的認領人</p>
            <div class="ui-rows" role="radiogroup" [attr.aria-labelledby]="labelId">
              @for (c of claimers(); track c.userId) {
                <ui-choice
                  ><input
                    type="radio"
                    name="claimer"
                    [checked]="chosen() === c.userId"
                    [disabled]="flow.sending()"
                    (change)="choose(c.userId, c.name)"
                  /><span>{{ c.name }}&#x3000;{{ c.quantity }} 個</span></ui-choice
                >
              }
            </div>
          </div>
          <button
            uiButton="text"
            size="small"
            class="others"
            type="button"
            [attr.aria-expanded]="others()"
            [attr.aria-controls]="otherId"
            [disabled]="flow.sending()"
            (click)="toggleOthers()"
          >
            其他人
          </button>
        }
        <div [id]="otherId" [hidden]="claimers().length > 0 && !others()" data-testid="other-user">
          <app-find-user
            [label]="appoint ? '主人的使用者 ID' : '新主人的使用者 ID'"
            [lookup]="data.lookupUser"
            (picked)="found($event)"
            (edited)="typed()"
            [locked]="flow.sending()"
          />
          @if (claimers().length) {
            <p class="muted">新主人不一定要認領過。</p>
          }
        </div>
        <app-flow-status [flow]="flow" [numbers]="numbers" (retry)="flow.load()" />
        @if (!edited() && flow.drawn(); as d) {
          @if (d.preview; as preview) {
            <p data-testid="change-text">{{ text() }}</p>
            @if (warning(); as w) {
              <p data-testid="share-warning">{{ w }}</p>
            }
            @if (!preview.receiverHasOrder) {
              <p class="muted">「{{ d.user.name }}」還沒有訂單，請填聯絡方式。</p>
              <ui-contact-fields
                [group]="contact"
                [platforms]="platforms"
                [errorOf]="contactError"
              />
            }
          } @else {
            <p>「{{ d.user.name }}」已經是第 {{ data.number }} 套的主人。</p>
          }
        }
      </div>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button
          uiButton="primary"
          type="button"
          [submitting]="flow.sending()"
          [disabled]="edited() || !flow.ready() || !flow.drawn()?.preview"
          (click)="confirm()"
        >
          {{ confirmLabel() }}
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
  styleUrl: './dialog.css',
})
export class OwnerDialogComponent {
  private readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<OwnerDialogData>(DIALOG_DATA);

  protected readonly appoint = this.data.mode === 'appoint';
  protected readonly title = this.appoint ? '開新的一套' : `第 ${this.data.number} 套換主人`;
  protected readonly numbers = new Map([[this.data.bundleId, this.data.number]]);
  protected readonly platforms = CONTACT_PLATFORMS;
  protected readonly contact = new FormGroup({
    platform: new FormControl(ContactPlatform.UNSPECIFIED, { nonNullable: true }),
    handle: new FormControl('', { nonNullable: true }),
    note: new FormControl('', { nonNullable: true }),
  });
  private readonly tried = signal(false);

  /** The ID field changed since its lookup: what is drawn is about another text. */
  protected readonly edited = signal(false);

  protected readonly labelId = `owner-claimers-${nextId}`;
  protected readonly otherId = `owner-other-${nextId++}`;
  private readonly injector = inject(Injector);
  private readonly finder = viewChild.required(FindUserComponent);
  private readonly bundle = signal(this.data.bundle);
  protected readonly claimers = computed(() => {
    const bundle = this.bundle();
    return this.appoint || !bundle ? [] : otherClaimers(bundle);
  });
  /** The claimer picked from the list; '' once the ID field speaks instead. */
  protected readonly chosen = signal('');
  /** 其他人 was pressed: the ID field shows under the list. */
  protected readonly others = signal(false);

  private user: PickedUser | null = null;
  private newId = '';

  protected readonly flow = new ChangeFlow<Drawn>({
    read: () => this.read(),
    done: (d) => !d.preview,
  });

  protected readonly text = computed(() => {
    const d = this.flow.drawn();
    if (!d?.preview) return '';
    if (this.appoint) {
      return appointText(d.user.name, this.data.number, d.preview.worstCaseAmount);
    }
    return d.bundle ? changeOwnerText(d.bundle, d.user.name, d.preview) : '';
  });

  /** 請小美當主人, once somebody was looked up. */
  protected readonly confirmLabel = computed(() => {
    if (!this.appoint) return '換主人';
    const name = this.edited() ? undefined : this.flow.drawn()?.user.name;
    return name ? `請${named(name)}當主人` : '指定主人';
  });

  /** The sentence about a confirmed share; `expected_confirmed_share` says it was drawn. */
  protected readonly warning = computed(() => {
    const d = this.flow.drawn();
    if (this.appoint || !d?.preview?.hasConfirmedShare || !d.bundle) return '';
    return shareStaysText(ownerName(d.bundle), hasUnsettled(d.data.bundles));
  });

  protected readonly contactError = (field: UiContactField): string =>
    this.tried() ? (contactErrors(this.contact.getRawValue())[field] ?? '') : '';

  protected choose(id: string, name: string): void {
    if (this.flow.sending()) return;
    this.finder().clear();
    this.chosen.set(id);
    this.ref.dirty.set(true);
    this.pick({ id, name });
  }

  protected found(user: PickedUser): void {
    if (this.flow.sending()) return;
    this.chosen.set('');
    this.pick(user);
  }

  protected typed(): void {
    this.chosen.set('');
    this.edited.set(true);
  }

  protected toggleOthers(): void {
    if (this.flow.sending()) return;
    this.others.update((open) => !open);
    if (this.others()) {
      afterNextRender(() => this.finder().focus(), { injector: this.injector });
    } else {
      this.closeOthers();
    }
  }

  /** Empties the ID field; with no claimer picked, what the field had drawn goes too. */
  private closeOthers(): void {
    this.finder().clear();
    this.edited.set(false);
    if (this.chosen()) return;
    this.user = null;
    this.flow.clear();
  }

  private pick(user: PickedUser): void {
    if (user.id !== this.user?.id) this.newId = crypto.randomUUID();
    this.user = user;
    this.edited.set(false);
    void this.flow.reload();
  }

  private async read(): Promise<Drawn> {
    const user = this.user;
    if (!user) throw new Error('nobody was looked up');
    const newId = this.newId;
    const data = await this.data.read();
    const bundle = data.bundles.find((b) => b.id === (this.appoint ? newId : this.data.bundleId));
    if (bundle) this.bundle.set(bundle);
    const made = this.appoint ? !!bundle : bundle?.owner?.userId === user.id;
    if (made) return { data, user, newId, bundle };
    const preview = await this.data.preview({
      change: this.appoint
        ? { case: 'openProductId', value: this.data.productId }
        : { case: 'changeBundleId', value: this.data.bundleId },
      userId: user.id,
    });
    return { data, user, newId, bundle, preview };
  }

  protected async confirm(): Promise<void> {
    const drawn = this.flow.drawn();
    const preview = drawn?.preview;
    if (!drawn || !preview) return;
    if (!preview.receiverHasOrder) {
      this.tried.set(true);
      if (Object.keys(contactErrors(this.contact.getRawValue())).length) return;
    }
    const warned = !!this.warning();
    const contact = this.contact.getRawValue();
    this.ref.submitting.set(true);
    const sent = await this.flow.send(() =>
      this.appoint
        ? this.data.open({
            id: drawn.newId,
            productId: this.data.productId,
            userId: drawn.user.id,
            contact: preview.receiverHasOrder ? undefined : contactInit(contact),
          })
        : this.data.change(changeOwnerRequest(drawn.user.id, preview, contact, warned)),
    );
    this.ref.submitting.set(false);
    if (sent) this.ref.close(true);
  }
}
