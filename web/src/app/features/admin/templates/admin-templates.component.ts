import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  type OnInit,
  signal,
} from '@angular/core';
import { Code, ConnectError } from '@connectrpc/connect';
import type {
  RateRoundingTemplate,
  SpecTemplate,
} from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  GroupBuyService,
  type RateTemplateWrite,
  type SpecTemplateWrite,
} from '../../../core/groupbuy/groupbuy.service';
import { UiButton } from '../../../shared/ui/button/button';
import { UiPage } from '../../../shared/ui/page/page';
import { UiSheet } from '../../../shared/ui/sheet/sheet';
import { UiConfirmDialog } from '../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../shared/ui/dialog/dialog.service';
import { UiSkeleton } from '../../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError } from '../../../shared/ui/state-card/state-card';
import { UiToastService } from '../../../shared/ui/toast/toast.service';
import { loadErrorReason, rpcErrorText, rpcServerText } from '../../../shared/utils/rpc-error';
import { describeRounding } from '../../manage/group-buy/settings/settings-form';
import { AdminHeaderComponent } from '../admin-header.component';
import { RateTemplateDialogComponent, type RateTemplateDialogData } from './rate-template-dialog';
import { SpecTemplateDialogComponent, type SpecTemplateDialogData } from './spec-template-dialog';

/** Someone else got there first: it is not on the server any more. */
export const GONE_TEXT = '這個模板已經被刪除了，列表已更新';

const ONLY_SYSADMIN = { [Code.PermissionDenied]: '只有系統管理員可以這樣做' };

/** The sentence for a failed save, shown beside the button that was pressed. */
function failureText(err: unknown): string {
  return rpcServerText(err, [Code.InvalidArgument], ONLY_SYSADMIN);
}

function isNotFound(err: unknown): boolean {
  return err instanceof ConnectError && err.code === Code.NotFound;
}

/**
 * /admin/templates: the 匯率進位模板 and the 規格模板
 * of the whole site, in the server's order, side by side from 768px. Each
 * sheet loads, fails and reloads on its own. 新增 and 編輯 share one form
 * (a dialog, a bottom sheet on phones); a row is pressed to edit, and 刪除 sits
 * at the end of the edit form: the form closes, then the page asks first.
 */
@Component({
  selector: 'app-admin-templates',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [AdminHeaderComponent, UiButton, UiPage, UiSheet, UiSkeleton, UiEmpty, UiLoadError],
  templateUrl: './admin-templates.component.html',
  styleUrl: './admin-templates.component.css',
})
export class AdminTemplatesComponent implements OnInit {
  private readonly groupBuys = inject(GroupBuyService);
  private readonly dialogs = inject(UiDialog);
  private readonly toast = inject(UiToastService);

  protected readonly rates = signal<RateRoundingTemplate[]>([]);
  protected readonly rateLoading = signal(true);
  protected readonly rateFailed = signal<{ reason: string } | null>(null);
  protected readonly rateRows = computed(() =>
    this.rates().map((t) => ({
      t,
      line: `${t.sourceCurrency}，匯率 ${t.exchangeRate}，${describeRounding(t.rounding?.method, t.rounding?.digit)}`,
    })),
  );

  protected readonly specs = signal<SpecTemplate[]>([]);
  protected readonly specLoading = signal(true);
  protected readonly specFailed = signal<{ reason: string } | null>(null);

  /** Drop the answer of a list request that a newer one has replaced. */
  private rateGeneration = 0;
  private specGeneration = 0;

  ngOnInit(): void {
    void this.loadRates();
    void this.loadSpecs();
  }

  protected async loadRates(): Promise<void> {
    const generation = ++this.rateGeneration;
    // Reloading keeps the old rows on screen (frontend.md「載入中」).
    this.rateFailed.set(null);
    try {
      const rows = await this.groupBuys.listRateRoundingTemplates();
      if (generation === this.rateGeneration) this.rates.set(rows);
    } catch (err) {
      if (generation === this.rateGeneration) this.rateFailed.set({ reason: loadErrorReason(err) });
    } finally {
      if (generation === this.rateGeneration) this.rateLoading.set(false);
    }
  }

  protected async loadSpecs(): Promise<void> {
    const generation = ++this.specGeneration;
    this.specFailed.set(null);
    try {
      const rows = await this.groupBuys.listSpecTemplates();
      if (generation === this.specGeneration) this.specs.set(rows);
    } catch (err) {
      if (generation === this.specGeneration) this.specFailed.set({ reason: loadErrorReason(err) });
    } finally {
      if (generation === this.specGeneration) this.specLoading.set(false);
    }
  }

  protected openRate(template: RateRoundingTemplate | null): void {
    let removing: RateRoundingTemplate | undefined;
    const data: RateTemplateDialogData = {
      template,
      run: this.saveRate,
      // One dialog at a time: the question comes up once this one has closed.
      remove: (t) => (removing = t),
    };
    this.dialogs
      .open(RateTemplateDialogComponent, { size: 'form', sheetOnPhone: true, data })
      .closed.subscribe(() => {
        if (removing) this.removeRate(removing);
      });
  }

  protected openSpec(template: SpecTemplate | null): void {
    let removing: SpecTemplate | undefined;
    const data: SpecTemplateDialogData = {
      template,
      run: this.saveSpec,
      remove: (t) => (removing = t),
    };
    this.dialogs
      .open(SpecTemplateDialogComponent, { size: 'form', sheetOnPhone: true, data })
      .closed.subscribe(() => {
        if (removing) this.removeSpec(removing);
      });
  }

  /** The rate form's save: create, or update with every field. */
  private readonly saveRate = async (
    payload: RateTemplateWrite,
    editing: RateRoundingTemplate | null,
  ): Promise<void> => {
    try {
      if (editing) await this.groupBuys.updateRateRoundingTemplate(editing.id, payload);
      else await this.groupBuys.createRateRoundingTemplate(payload);
    } catch (err) {
      if (editing && isNotFound(err)) {
        void this.loadRates();
        throw new Error(GONE_TEXT, { cause: err });
      }
      throw new Error(failureText(err), { cause: err });
    }
    this.toast.show(editing ? '已儲存' : '已新增');
    await this.loadRates();
  };

  private readonly saveSpec = async (
    payload: SpecTemplateWrite,
    editing: SpecTemplate | null,
  ): Promise<void> => {
    try {
      if (editing) await this.groupBuys.updateSpecTemplate(editing.id, payload);
      else await this.groupBuys.createSpecTemplate(payload);
    } catch (err) {
      if (editing && isNotFound(err)) {
        void this.loadSpecs();
        throw new Error(GONE_TEXT, { cause: err });
      }
      throw new Error(failureText(err), { cause: err });
    }
    this.toast.show(editing ? '已儲存' : '已新增');
    await this.loadSpecs();
  };

  protected removeRate(t: RateRoundingTemplate): void {
    this.confirmDelete(
      '團購',
      async () => {
        await this.groupBuys.deleteRateRoundingTemplate(t.id);
      },
      () => this.loadRates(),
    );
  }

  protected removeSpec(t: SpecTemplate): void {
    this.confirmDelete(
      '商品',
      async () => {
        await this.groupBuys.deleteSpecTemplate(t.id);
      },
      () => this.loadSpecs(),
    );
  }

  /**
   * 刪除這個模板？ The consequence is in the body: applying a template is a
   * copy (GLOSSARY), so what already used it keeps its values.
   */
  private confirmDelete(
    users: '團購' | '商品',
    remove: () => Promise<void>,
    reload: () => Promise<void>,
  ): void {
    this.dialogs.open(UiConfirmDialog, {
      data: {
        title: '刪除這個模板？',
        body: `刪除後無法復原。已經套用這個模板的${users}不受影響。`,
        action: '刪除',
        run: async () => {
          try {
            await remove();
          } catch (err) {
            if (isNotFound(err)) {
              void reload();
              throw new Error(GONE_TEXT, { cause: err });
            }
            throw new Error(rpcErrorText(err, ONLY_SYSADMIN), { cause: err });
          }
          this.toast.show('已刪除');
          await reload();
        },
      },
    });
  }
}
