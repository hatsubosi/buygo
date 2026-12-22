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

export interface CheckinQrData {
  /** {site}/checkin/{code}: what the QR holds. */
  url: string;
  eventTitle: string;
  /** The registrant's display name. */
  name: string;
  /** 入場 ×1、午餐便當 ×1 */
  items: string;
}

/**
 * 報到 QR: drawn in the browser by the qrcode package,
 * black on white with error correction M and a 4-module quiet zone, also in
 * dark mode. The code's text is not shown: nobody types it.
 */
@Component({
  selector: 'app-checkin-qr-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton, UiDialogFrame],
  template: `
    <ui-dialog-frame title="報到 QR" [error]="saveError()">
      <div class="qr" data-testid="checkin-qr" [attr.data-checkin-url]="data.url">
        <canvas #canvas role="img" aria-label="報到 QR，現場給主辦人掃描"></canvas>
      </div>
      @if (failed()) {
        <p class="muted" role="alert">QR 畫不出來，請關掉再開一次。</p>
      }
      <p class="who">
        <strong>{{ data.name }}</strong>
        <span>{{ data.eventTitle }}</span>
        @if (data.items) {
          <span class="muted small">{{ data.items }}</span>
        }
      </p>
      <p class="muted small">
        現場請出示給主辦人掃描。可以先存成圖片，自己沒有網路時出示圖片也可以。
      </p>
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
export class CheckinQrDialogComponent {
  protected readonly data = inject<CheckinQrData>(DIALOG_DATA);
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
      await saveQrImage(this.canvas().nativeElement, this.data.eventTitle);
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
): CheckinQrData {
  return {
    url: checkinUrl(origin, r.checkinCode),
    eventTitle,
    name: r.user?.displayName ?? '',
    items: r.items.map((i) => `${i.itemName} ×${i.quantity}`).join('、'),
  };
}
