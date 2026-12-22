import { DIALOG_DATA } from '@angular/cdk/dialog';
import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  type ElementRef,
  inject,
  Injectable,
  signal,
  viewChild,
} from '@angular/core';
import type { Registration } from '../../../core/api/gen/buygo/v1/event_pb';
import { UiButton } from '../../../shared/ui/button/button';
import { UiDialogFrame } from '../../../shared/ui/dialog/dialog-frame';
import { checkinUrl } from '../../checkin/checkin-view';
import { saveQrImage } from './qr-image';

/** The QR's side on screen, in CSS pixels (at least 240). */
export const QR_SIZE = 248;

/**
 * Draws a QR on a canvas in the browser (the qrcode package; the code never
 * leaves the page): black on white, error correction M, a 4-module quiet
 * zone, drawn at twice its size so it stays sharp on dense screens.
 * The package is fetched when the first QR is drawn, not with the pages that
 * can open one.
 */
@Injectable({ providedIn: 'root' })
export class QrDrawer {
  async draw(canvas: HTMLCanvasElement, text: string): Promise<void> {
    const { drawQr } = await import('./qr-draw');
    await drawQr(canvas, text, QR_SIZE * 2);
    canvas.style.width = `${QR_SIZE}px`;
    canvas.style.height = `${QR_SIZE}px`;
  }
}

/** What the dialog shows: a 報到 QR or a 取貨 QR, in the words the data carries. */
export interface QrDialogData {
  kind: 'checkin' | 'pickup';
  dialogTitle: string;
  /** The canvas's aria-label. */
  canvasLabel: string;
  hint: string;
  /** What the saved picture's file name starts with. */
  filePrefix: string;
  /** What the QR holds. */
  url: string;
  /** The event's or group buy's title; the saved picture holds only it and the QR. */
  subject: string;
  /** The display name of the member who shows it. */
  name: string;
  /** 入場 ×1、午餐便當 ×1; empty shows no line. */
  items: string;
}

/**
 * 報到 QR and 取貨 QR: drawn in the browser by the qrcode package,
 * black on white with error correction M and a 4-module quiet zone, also in
 * dark mode. The code's text is not shown: nobody types it.
 */
@Component({
  selector: 'app-qr-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton, UiDialogFrame],
  template: `
    <ui-dialog-frame [title]="data.dialogTitle" [error]="saveError()">
      <div
        class="qr"
        [attr.data-testid]="data.kind + '-qr'"
        [attr.data-checkin-url]="data.kind === 'checkin' ? data.url : null"
        [attr.data-pickup-url]="data.kind === 'pickup' ? data.url : null"
      >
        <canvas #canvas role="img" [attr.aria-label]="data.canvasLabel"></canvas>
      </div>
      @if (failed()) {
        <p class="muted" role="alert">QR 畫不出來，請關掉再開一次。</p>
      }
      <p class="who">
        <strong>{{ data.name }}</strong>
        <span>{{ data.subject }}</span>
        @if (data.items) {
          <span class="muted small">{{ data.items }}</span>
        }
      </p>
      <p class="muted small">{{ data.hint }}</p>
      <ng-container uiDialogFooter>
        @if (!failed()) {
          <button uiButton="secondary" type="button" [disabled]="!drawn()" (click)="save()">
            存成圖片
          </button>
        }
      </ng-container>
    </ui-dialog-frame>
  `,
  styles: `
    .qr {
      display: flex;
      justify-content: center;
      width: fit-content;
      margin: 0 auto;
      /* White in both colour sets: a scanner needs black on white. */
      background: #fff;
      border-radius: var(--radius-card);
    }
    canvas {
      display: block;
    }
    .who {
      display: flex;
      flex-direction: column;
      align-items: center;
      gap: 2px;
      margin: 12px 0 4px;
      text-align: center;
    }
    .muted {
      color: var(--text-muted);
    }
    .small {
      font-size: 13px;
    }
    p.muted {
      text-align: center;
    }
  `,
})
export class QrDialogComponent {
  protected readonly data = inject<QrDialogData>(DIALOG_DATA);
  private readonly drawer = inject(QrDrawer);
  private readonly canvas = viewChild.required<ElementRef<HTMLCanvasElement>>('canvas');
  protected readonly failed = signal(false);
  protected readonly drawn = signal(false);
  protected readonly saveError = signal('');

  constructor() {
    afterNextRender(() => void this.draw());
  }

  private async draw(): Promise<void> {
    try {
      await this.drawer.draw(this.canvas().nativeElement, this.data.url);
      this.drawn.set(true);
    } catch {
      this.failed.set(true);
    }
  }

  protected async save(): Promise<void> {
    this.saveError.set('');
    try {
      await saveQrImage(this.canvas().nativeElement, this.data.subject, this.data.filePrefix);
    } catch {
      this.saveError.set('圖片存不了，請再試一次。');
    }
  }
}

/** The dialog's data for one of the member's own registrations (it carries the code). */
export function checkinQrData(
  origin: string,
  r: Pick<Registration, 'checkinCode' | 'eventTitle' | 'items' | 'user'>,
  eventTitle = r.eventTitle,
): QrDialogData {
  return {
    kind: 'checkin',
    dialogTitle: '報到 QR',
    canvasLabel: '報到 QR，現場給主辦人掃描',
    hint: '現場請出示給主辦人掃描。可以先存成圖片，自己沒有網路時出示圖片也可以。',
    filePrefix: '報到QR',
    url: checkinUrl(origin, r.checkinCode),
    subject: eventTitle,
    name: r.user?.displayName ?? '',
    items: r.items.map((i) => `${i.itemName} ×${i.quantity}`).join('、'),
  };
}
