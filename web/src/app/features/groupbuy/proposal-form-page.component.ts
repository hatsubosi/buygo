import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  inject,
  signal,
} from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';

import { ContactPlatform } from '../../core/api/gen/buygo/v1/common_pb';
import { ProposalStatus, type Order, type Proposal } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { contactInit, type ContactDraft } from '../../core/groupbuy/order-draft';
import { formatTwd, groupDigits } from '../../core/groupbuy/money-format';
import { orderErrorDetail } from '../../core/groupbuy/order-error';
import { pricerOf, unitOf } from '../../core/groupbuy/proposal-price';
import { pageSubject } from '../../core/layout/page-title';
import { UiAlert } from '../../shared/ui/alert/alert';
import { UiButton } from '../../shared/ui/button/button';
import { UiChoice } from '../../shared/ui/choice/choice';
import { UiContactFields } from '../../shared/ui/contact-fields/contact-fields';
import { UiField, UiInput } from '../../shared/ui/field/field';
import { UiSheet } from '../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError, UiNotFound } from '../../shared/ui/state-card/state-card';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import { isNotFound, loadErrorReason, rpcServerText } from '../../shared/utils/rpc-error';
import { CONTACT_PLATFORMS, contactErrors, defaultContact, type ContactField } from './checkout';
import { OrderStepComponent } from './order-step';
import {
  canPropose,
  proposalErrors,
  proposalPhase,
  proxyFeeSentence,
  toProposalInput,
  type ProposalDraft,
  type ProposalField,
} from './proposals';
import { GroupBuyShop } from './shop.store';

type Field = ProposalField | Exclude<ContactField, 'note'> | 'notice';

/** The order fields are checked and focused in. */
const FIELD_ORDER: Field[] = [
  'url',
  'name',
  'specName',
  'price',
  'quantity',
  'note',
  'platform',
  'handle',
  'notice',
];

/** A pending proposal is among the newest 100 the member has, which is all there can be (PX-06). */
const ALL_PROPOSALS = 100;

/**
 * /g/:id/proposals/new and /g/:id/proposals/:proposalId/edit: what the member
 * wants bought (PX-03). A new one asks for the contact and the notice when the
 * group buy has neither from them yet (PX-04).
 */
@Component({
  selector: 'app-proposal-form-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    RouterLink,
    OrderStepComponent,
    UiAlert,
    UiButton,
    UiChoice,
    UiContactFields,
    UiEmpty,
    UiField,
    UiInput,
    UiLoadError,
    UiNotFound,
    UiSheet,
    UiSkeleton,
  ],
  templateUrl: './proposal-form-page.component.html',
  styleUrl: './proposal-form-page.component.css',
})
export class ProposalFormPageComponent {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly auth = inject(AuthService);
  private readonly groupBuys = inject(GroupBuyService);
  private readonly toast = inject(UiToastService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  protected readonly shop = inject(GroupBuyShop);

  protected readonly id = signal('');
  /** The proposal being edited; empty for a new one. */
  protected readonly editId = signal('');
  protected readonly ready = signal(false);
  protected readonly failed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  /** Why there is no form: not open, or the proposal cannot be edited. */
  protected readonly blocked = signal('');
  protected readonly sending = signal(false);
  protected readonly failure = signal('');
  protected readonly askContact = signal(false);
  protected readonly askNotice = signal(false);
  protected readonly agreed = signal(false);
  protected readonly platforms = CONTACT_PLATFORMS;

  protected readonly form = new FormGroup({
    url: new FormControl('', { nonNullable: true }),
    name: new FormControl('', { nonNullable: true }),
    specName: new FormControl('', { nonNullable: true }),
    price: new FormControl('', { nonNullable: true }),
    quantity: new FormControl('1', { nonNullable: true }),
    note: new FormControl('', { nonNullable: true }),
    platform: new FormControl<ContactPlatform>(ContactPlatform.UNSPECIFIED, { nonNullable: true }),
    handle: new FormControl('', { nonNullable: true }),
  });
  private readonly value = toSignal(this.form.valueChanges, {
    initialValue: this.form.getRawValue(),
  });

  private readonly touched = signal<ReadonlySet<Field>>(new Set());
  private readonly submitted = signal(false);

  private readonly draft = computed<ProposalDraft>(() => {
    const v = { ...this.form.getRawValue(), ...this.value() };
    return {
      url: v.url,
      name: v.name,
      specName: v.specName,
      price: v.price,
      quantity: v.quantity,
      note: v.note,
    };
  });
  private readonly contact = computed<ContactDraft>(() => {
    const v = { ...this.form.getRawValue(), ...this.value() };
    return { platform: v.platform, handle: v.handle, note: '' };
  });
  private readonly errors = computed<Partial<Record<Field, string>>>(() => ({
    ...proposalErrors(this.draft()),
    ...(this.askContact() ? contactErrors(this.contact()) : {}),
    ...(this.askNotice() && !this.agreed() ? { notice: '請先閱讀並同意注意事項' } : {}),
  }));

  protected readonly heading = computed(() => (this.editId() ? '修改提出的商品' : '提出商品'));
  protected readonly currency = computed(
    () => this.shop.groupBuy()?.settings?.sourceCurrency || 'TWD',
  );
  protected readonly fee = computed(() => {
    const gb = this.shop.groupBuy();
    return gb ? proxyFeeSentence(gb) : '';
  });
  /**
   * What the typed price and quantity come to in NT$, converted as the
   * manager's accept dialog converts them. Empty under whole-order pricing
   * and while either cannot be read.
   */
  protected readonly estimate = computed(() => {
    const gb = this.shop.groupBuy();
    const errors = this.errors();
    if (!gb || errors.price || errors.quantity) return '';
    const pricer = pricerOf(gb);
    if (pricer.wholeOrder) return '';
    const { priceOriginal, quantity } = toProposalInput(this.draft());
    const one = unitOf(pricer, priceOriginal, gb.viewerIsVip);
    if (!one) return '';
    const times = `× ${groupDigits(String(quantity))}`;
    const each = quantity > 1 ? ` ${times}` : '';
    const fee = one.fee > 0n ? `＋代購費 ${formatTwd(one.fee)}${each}` : '';
    const total = (one.unit + one.fee) * BigInt(quantity);
    return `約 ${formatTwd(one.unit)} ${times}${fee}，共約 ${formatTwd(total)}（估計）`;
  });
  private generation = 0;

  constructor() {
    pageSubject(() => this.shop.groupBuy()?.settings?.title);
    this.route.paramMap.pipe(takeUntilDestroyed()).subscribe((params) => {
      this.id.set(params.get('id') ?? '');
      this.editId.set(params.get('proposalId') ?? '');
      void this.load();
    });
  }

  protected async load(): Promise<void> {
    const generation = ++this.generation;
    const editing = this.editId();
    this.ready.set(false);
    this.failed.set(null);
    this.notFound.set(false);
    this.blocked.set('');
    this.failure.set('');
    this.submitted.set(false);
    this.touched.set(new Set());
    this.agreed.set(false);
    this.form.reset();
    try {
      const [, mine] = await Promise.all([
        this.shop.load(this.id()),
        this.groupBuys.listMyProposals(this.id(), 0, ALL_PROPOSALS),
      ]);
      const gb = this.shop.groupBuy();
      if (generation !== this.generation || !gb || gb.id !== this.id()) return;
      if (editing) {
        this.blocked.set(
          this.fill(
            mine.proposals.find((p) => p.id === editing),
            proposalPhase(gb, new Date()) === 'open',
          ),
        );
      } else if (!canPropose(gb, new Date())) {
        this.blocked.set('這個團購目前不能提出商品');
      } else {
        this.askContact.set(!mine.hasContact);
        this.askNotice.set(!!gb.settings?.noticeText.trim() && !mine.noticeAgreed);
        if (!mine.hasContact) await this.fillContact(gb.id);
      }
      if (generation === this.generation) this.ready.set(true);
    } catch (err) {
      if (generation !== this.generation) return;
      if (err instanceof ConnectError && err.code === Code.Unauthenticated) return;
      if (isNotFound(err)) this.notFound.set(true);
      else this.failed.set({ reason: loadErrorReason(err) });
    }
  }

  /** Fills the form with the proposal; else says why it cannot be edited. */
  private fill(p: Proposal | undefined, open: boolean): string {
    this.askContact.set(false);
    this.askNotice.set(false);
    if (!p) return '找不到這一筆，可能已經撤回';
    if (p.status !== ProposalStatus.PENDING) return '這一筆已經處理過了，不能修改';
    if (!open) return '團購目前沒有開放，不能修改提出';
    this.form.patchValue({
      url: p.url,
      name: p.name,
      specName: p.specName,
      price: p.priceOriginal,
      quantity: String(p.quantity),
      note: p.note,
    });
    return '';
  }

  /** The contact to start from, as on the checkout page. */
  private async fillContact(groupBuyId: string): Promise<void> {
    let others: Order[] = [];
    try {
      others = (await this.groupBuys.getMyOrders()).orders;
    } catch {
      // Without the other orders the profile's default is still offered.
    }
    const c = defaultContact(this.shop.order(), this.auth.user(), others, groupBuyId);
    this.form.patchValue({ platform: c.platform, handle: c.handle });
  }

  protected readonly errorOf = (field: Field | 'note'): string => this.error(field);

  protected leave(field: Field | 'note'): void {
    this.touched.update((s) => new Set(s).add(field));
  }

  protected error(field: Field): string {
    const shown = this.submitted() || this.touched().has(field);
    return shown ? (this.errors()[field] ?? '') : '';
  }

  protected toggle(event: Event): void {
    this.agreed.set((event.target as HTMLInputElement).checked);
  }

  protected async send(): Promise<void> {
    if (this.sending() || !this.ready() || this.blocked()) return;
    this.submitted.set(true);
    this.failure.set('');
    const first = FIELD_ORDER.find((f) => this.errors()[f]);
    if (first) {
      this.focus(first);
      return;
    }
    this.sending.set(true);
    try {
      const input = toProposalInput(this.draft());
      if (this.editId()) {
        await this.groupBuys.updateMyProposal(this.editId(), input);
      } else {
        await this.groupBuys.proposeProduct(
          this.id(),
          input,
          this.askContact() ? contactInit(this.contact()) : undefined,
          this.askNotice() && this.agreed(),
        );
      }
      this.toast.show('已送出，等主辦人審核');
      await this.router.navigate(['/g', this.id(), 'proposals']);
    } catch (err) {
      // A notice added since the page was read: show it, to be agreed to.
      if (orderErrorDetail(err)?.reason === 'NOTICE_REQUIRED') {
        await this.shop.load(this.id());
        this.askNotice.set(true);
      }
      this.failure.set(
        rpcServerText(
          err,
          [Code.InvalidArgument, Code.FailedPrecondition, Code.ResourceExhausted, Code.Aborted],
          // A new one has nothing to be gone but the group buy itself (PX-02).
          { [Code.NotFound]: this.editId() ? '這一筆已經不在了' : '找不到這個團購' },
        ),
      );
    } finally {
      this.sending.set(false);
    }
  }

  private focus(field: Field): void {
    // Wait for the error text to render so the field reads with it.
    setTimeout(() => {
      this.host.nativeElement.querySelector<HTMLElement>(`[data-field="${field}"]`)?.focus();
    });
  }
}
