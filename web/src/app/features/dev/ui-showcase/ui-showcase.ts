import { KeyValuePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { FormControl, FormGroup } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { Busy } from '../../../core/layout/busy';
import { Theme, type ThemeChoice } from '../../../core/layout/theme';
import { UiAlert } from '../../../shared/ui/alert/alert';
import { UiBottomBar } from '../../../shared/ui/bottom-bar/bottom-bar';
import { UiButton } from '../../../shared/ui/button/button';
import { UiChip } from '../../../shared/ui/chip/chip';
import { UiChoice } from '../../../shared/ui/choice/choice';
import { UiColumns } from '../../../shared/ui/columns/columns';
import { UiContactFields } from '../../../shared/ui/contact-fields/contact-fields';
import { UiCopy } from '../../../shared/ui/copy/copy';
import { UiDialog, type UiDialogSize } from '../../../shared/ui/dialog/dialog.service';
import { UiFact, UiFacts } from '../../../shared/ui/facts/facts';
import { UiField, UiInput } from '../../../shared/ui/field/field';
import { UiAdd, UiAdds } from '../../../shared/ui/add/add';
import { UiDue, type UiDueFigure } from '../../../shared/ui/due/due';
import { UiSaveBar } from '../../../shared/ui/save-bar/save-bar';
import { UiSettings, type UiSettingsGroup } from '../../../shared/ui/settings/settings';
import { UiFilters, type UiFilterOption } from '../../../shared/ui/filters/filters';
import { UiCollapse } from '../../../shared/ui/collapse/collapse';
import { UiFold } from '../../../shared/ui/fold/fold';
import { UiIcon } from '../../../shared/ui/icon/icon';
import { UiImagePick } from '../../../shared/ui/image-pick/image-pick';
import { UiKeptTextComponent } from '../../../shared/ui/kept-text/kept-text';
import { UiLogo } from '../../../shared/ui/logo/logo';
import { UiMore } from '../../../shared/ui/more/more';
import { UiPageHeader } from '../../../shared/ui/page/page';
import { UiReread } from '../../../shared/ui/reread/reread';
import { UiRow } from '../../../shared/ui/row/row';
import { UiSegmented, type UiSegment } from '../../../shared/ui/segmented/segmented';
import { UiRoute, type UiRouteStop } from '../../../shared/ui/route/route';
import { UiPair, UiSheet } from '../../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError, UiNotFound } from '../../../shared/ui/state-card/state-card';
import { UiStepper } from '../../../shared/ui/stepper/stepper';
import { UiSteps } from '../../../shared/ui/steps/steps';
import { UiSummary, UiSummaryLine } from '../../../shared/ui/summary/summary';
import { UiStationNames, UiStations, type UiStation } from '../../../shared/ui/stations/stations';
import { UiTabs, type UiTabLink } from '../../../shared/ui/tabs/tabs';
import { STATUS_TONES, UiTag, type UiTagTone } from '../../../shared/ui/tag/tag';
import { UiToastService } from '../../../shared/ui/toast/toast.service';
import { ProductImageComponent } from '../../groupbuy/product-image';
import { DemoConfirmDialog, DemoFormDialog, DemoSheet, DemoWideDialog } from './demo-dialogs';

const GROUP_TITLES: Record<keyof typeof STATUS_TONES, string> = {
  product: '商品狀態',
  payment: '付款狀態',
  attendance: '出席',
  groupBuy: '團購狀態',
  proposal: '提出的商品',
  announcement: '公告',
  cost: '費用',
};

/**
 * /dev/ui — every shared/ui component with its variants and states, for
 * development and screenshots. Not routed in production builds.
 */
@Component({
  selector: 'app-ui-showcase',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    KeyValuePipe,
    UiAlert,
    UiBottomBar,
    UiButton,
    UiChip,
    UiChoice,
    UiColumns,
    UiContactFields,
    UiCopy,
    UiFact,
    UiFacts,
    UiField,
    UiAdd,
    UiAdds,
    UiDue,
    UiSaveBar,
    UiSettings,
    UiFilters,
    UiCollapse,
    UiReread,
    UiFold,
    UiIcon,
    UiImagePick,
    UiKeptTextComponent,
    UiLogo,
    UiMore,
    UiInput,
    UiPageHeader,
    UiRow,
    ProductImageComponent,
    RouterLink,
    UiSegmented,
    UiPair,
    UiRoute,
    UiSheet,
    UiSkeleton,
    UiEmpty,
    UiLoadError,
    UiNotFound,
    UiStepper,
    UiSteps,
    UiSummary,
    UiStationNames,
    UiStations,
    UiSummaryLine,
    UiTabs,
    UiTag,
  ],
  templateUrl: './ui-showcase.html',
  styleUrl: './ui-showcase.css',
})
export class UiShowcase {
  private readonly dialog = inject(UiDialog);
  protected readonly toasts = inject(UiToastService);
  private readonly theme = inject(Theme);
  private readonly busy = inject(Busy);

  protected readonly looks: UiSegment<ThemeChoice>[] = [
    { value: 'system', label: '跟隨系統' },
    { value: 'light', label: '淺色' },
    { value: 'dark', label: '深色' },
  ];
  protected readonly look = this.theme.choice;
  protected readonly tagLooks: { tone: UiTagTone; label: string }[] = [
    { tone: 'neutral', label: '還沒開始' },
    { tone: 'selected', label: '正在走' },
    { tone: 'warn', label: '要處理' },
    { tone: 'danger', label: '失敗' },
    { tone: 'done', label: '已完成' },
    { tone: 'closed', label: '已結束' },
  ];

  protected readonly variants = ['primary', 'secondary', 'text', 'danger', 'text-danger'] as const;
  protected readonly variantNames = {
    primary: '主要',
    secondary: '次要',
    text: '文字',
    danger: '危險',
    'text-danger': '危險文字',
  };
  protected readonly statusGroups = STATUS_TONES;
  protected readonly groupTitles = GROUP_TITLES;
  protected readonly keepOrder = (): number => 0;
  protected readonly filterOptions: UiFilterOption<string>[] = [
    { value: 'all', label: '全部', count: 3 },
    { value: 'ready', label: '有貨可出', count: 2 },
    { value: 'unpaid', label: '未付清', count: 2 },
    { value: 'store', label: '待填超商資料', count: 0 },
  ];
  protected readonly filterValue = signal('all');
  protected readonly dueFigures: UiDueFigure[] = [
    { label: '待確認・轉帳', value: 'NT$924' },
    { label: '後五碼', value: '40217', spaced: true },
  ];
  protected readonly dueDone: UiDueFigure[] = [{ label: '現金', value: 'NT$300' }];
  protected readonly stationNames = ['下單完成', '海外抵達', '海外發送', '國內抵達', '發送完成'];
  protected readonly stationRows: { name: string; pieces: number; cells: UiStation[] }[] = [
    { name: 'user2', pieces: 3, cells: this.stations(3, 0, 0, 0, 0) },
    { name: 'user3', pieces: 4, cells: this.stations(1, 1, 0, 2, 0) },
    { name: 'user4', pieces: 0, cells: this.stations(0, 0, 0, 0, 0) },
  ];
  /** The first is this page, so it shows as the current tab. */
  protected readonly tabs: UiTabLink[] = [
    { label: '元件展示', link: '/dev/ui' },
    { label: '訂單', link: '/orders' },
    { label: '付款', link: '/manage', note: '2 待確認' },
    { label: '費用與獲利', link: '/me' },
  ];

  protected readonly payMethods: UiSegment<'cash' | 'transfer'>[] = [
    { value: 'cash', label: '現金' },
    { value: 'transfer', label: '轉帳' },
  ];
  protected readonly payMethod = signal<'cash' | 'transfer'>('cash');
  protected readonly saveDirty = signal(true);
  protected readonly settingsIndex: UiSettingsGroup[] = [
    { name: '常改的', items: [{ id: 'demo-status', label: '狀態與截止' }] },
    {
      name: '錢與取貨',
      items: [
        { id: 'demo-price', label: '價格換算' },
        { id: 'demo-pay', label: '收款', changed: true },
      ],
    },
  ];
  protected readonly settingsAsked = signal('');
  protected readonly stampRound = signal(0);
  protected readonly collapseOpen = signal(true);

  protected rereadDemo(): void {
    void this.busy.reread(new Promise((resolve) => setTimeout(resolve, 2000)));
  }
  protected readonly shareHows: UiSegment<string>[] = [
    { value: 'none', label: '不分攤' },
    { value: 'amount', label: '按商品金額比例' },
    { value: 'head', label: '按人頭平分' },
    { value: 'quantity', label: '按件數' },
  ];
  protected readonly shareHow = signal('amount');
  protected readonly contact = new FormGroup({
    platform: new FormControl(0, { nonNullable: true }),
    handle: new FormControl('', { nonNullable: true }),
    note: new FormControl('', { nonNullable: true }),
  });
  protected readonly contactPlatforms = [
    { value: 1, label: 'LINE' },
    { value: 2, label: 'Discord' },
  ];
  protected readonly noError = (): string => '';
  protected readonly routeStops: UiRouteStop[] = [
    { label: '下單完成', passed: true },
    { label: '海外抵達', note: '2 件' },
    { label: '海外發送', passed: true },
    { label: '國內抵達', note: '1 件' },
    { label: '發送完成' },
  ];
  protected readonly qtyNormal = signal(1);
  protected readonly qtyMin = signal(0);
  protected readonly qtyMax = signal(2);
  protected readonly showSkeleton = signal(true);
  protected readonly bars: UiSegment<'none' | 'row' | 'column'>[] = [
    { value: 'none', label: '不顯示' },
    { value: 'row', label: '金額與按鈕' },
    { value: 'column', label: '按鈕與說明' },
  ];
  protected readonly bar = signal<'none' | 'row' | 'column'>('none');

  protected chooseLook(choice: ThemeChoice | undefined): void {
    if (choice) this.theme.choose(choice);
  }

  protected openDialog(size: UiDialogSize): void {
    if (size === 'confirm') this.dialog.open(DemoConfirmDialog, { size });
    else if (size === 'form') this.dialog.open(DemoFormDialog, { size });
    else this.dialog.open(DemoWideDialog, { size });
  }

  protected openSheet(): void {
    this.dialog.open(DemoSheet, { sheet: true });
  }

  protected reloadSkeleton(): void {
    this.showSkeleton.set(false);
    queueMicrotask(() => this.showSkeleton.set(true));
  }

  private stations(...counts: number[]): UiStation[] {
    return this.stationNames.map((name, i) => ({
      name,
      count: counts[i],
      ready: name === '國內抵達',
    }));
  }
}
