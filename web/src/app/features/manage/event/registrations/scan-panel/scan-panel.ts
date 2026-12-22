import { FocusTrapFactory, type FocusTrap } from '@angular/cdk/a11y';
import { createBlockScrollStrategy } from '@angular/cdk/overlay';
import { DOCUMENT } from '@angular/common';
import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  type ElementRef,
  inject,
  Injector,
  input,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import type { Registration } from '../../../../../core/api/gen/buygo/v1/event_pb';
import { EventService } from '../../../../../core/event/event.service';
import { Camera } from '../../../../../core/scan/camera';
import { QrReader, type QrRead } from '../../../../../core/scan/qr-reader';
import { UiAlert } from '../../../../../shared/ui/alert/alert';
import { registrantName } from '../../../../../core/event/registrant-name';
import { UiButton } from '../../../../../shared/ui/button/button';
import { loadErrorReason } from '../../../../../shared/utils/rpc-error';
import { checkinCodeOf } from '../../../../checkin/checkin-view';

/** How long the camera's picture rests between two looks at it. */
export const SCAN_EVERY_MS = 200;
/** A code still in front of the camera is not looked up again; out of sight this long, it is. */
export const SAME_CODE_MS = 3000;

/** What the last code read turned out to be. */
export type ScanResult =
  | { kind: 'none' }
  | { kind: 'hit'; registration: Registration }
  | { kind: 'not-code' }
  | { kind: 'not-found' }
  | { kind: 'other'; registration: Registration }
  | { kind: 'failed'; reason: string };

/** A registration of this event was scanned, with the code that found it. */
export interface ScanFound {
  registration: Registration;
  code: string;
}

/**
 * 掃報到碼, inside 報名與出席: the camera stays on at the top, and under it
 * is whoever was scanned last. The page projects that person's registration
 * (the same one its list shows), so attendance and payment are recorded
 * here, and the next code simply replaces it. Nothing is written by
 * scanning: a code read twice shows the same person as they are now.
 *
 * A code that cannot be used says why under the camera, which stays on:
 * not a 報到 QR, no such registration (or not this manager's, the server
 * says the same for both), or a registration of another event this manager
 * runs, which is named and linked but not recorded here.
 *
 * A phone gets the whole screen, a wide screen a box in the middle. It is
 * not a UiDialog: 記一筆現場收款 opens one over it. The camera is turned off
 * when the panel goes away or the tab is hidden.
 *
 * `<app-scan-panel [eventId]="id" (found)="scanned.set($event)" (closed)="scanning.set(false)">
 *    … the scanned registration …
 *  </app-scan-panel>`
 */
@Component({
  selector: 'app-scan-panel',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiAlert, UiButton],
  templateUrl: './scan-panel.html',
  styleUrl: './scan-panel.css',
  host: {
    '(document:visibilitychange)': 'visibility()',
    '(document:keydown.escape)': 'escape($event)',
    '(click)': 'outside($event)',
  },
})
export class ScanPanelComponent {
  private readonly events = inject(EventService);
  private readonly cameras = inject(Camera);
  private readonly reader = inject(QrReader);
  private readonly document = inject(DOCUMENT);
  private readonly traps = inject(FocusTrapFactory);
  /** The page under the panel does not scroll while it is open (as under a dialog). */
  private readonly scroll = createBlockScrollStrategy(inject(Injector));

  /** The event whose registrations are recorded here. */
  readonly eventId = input.required<string>();
  /** A registration of this event to show, or null when the last code gave none. */
  readonly found = output<ScanFound | null>();
  /** 回名單, or 回名單搜尋 when the camera cannot be used. */
  readonly closed = output<'back' | 'search'>();

  private readonly video = viewChild<ElementRef<HTMLVideoElement>>('video');
  private readonly panel = viewChild.required<ElementRef<HTMLElement>>('panel');

  /** off: there is no camera, or it may not be used. */
  protected readonly camera = signal<'starting' | 'on' | 'off'>('starting');
  protected readonly result = signal<ScanResult>({ kind: 'none' });
  protected readonly tip = computed(() => {
    if (this.camera() === 'off') {
      return '開不了相機。請在瀏覽器允許這個網站使用相機，再按一次「掃報到碼」。';
    }
    const result = this.result();
    switch (result.kind) {
      case 'hit':
        return `掃到了：${registrantName(result.registration)}`;
      case 'not-code':
        return '這不是報到碼';
      case 'not-found':
        return '查不到';
      case 'other':
        return '這是別的活動的報名';
      case 'failed':
        return '讀取失敗';
      default:
        return '把報到碼對準框內';
    }
  });

  /** The other event a scanned registration belongs to, and its list. */
  protected readonly other = computed(() => {
    const result = this.result();
    if (result.kind !== 'other') return null;
    return {
      title: result.registration.eventTitle,
      link: ['/manage/e', result.registration.eventId, 'registrations'],
    };
  });
  protected readonly failedReason = computed(() => {
    const result = this.result();
    return result.kind === 'failed' ? result.reason : '';
  });

  private stream: MediaStream | null = null;
  private read: QrRead | null = null;
  private timer?: ReturnType<typeof setTimeout>;
  private gone = false;
  /** Counts the starts, so a camera that opens after the panel moved on is closed again. */
  private round = 0;
  private lastText = '';
  private lastAt = 0;

  constructor() {
    // The keyboard stays inside the panel, and goes back to where it was when the panel closes.
    const before = this.document.activeElement;
    let trap: FocusTrap | undefined;
    this.scroll.enable();
    afterNextRender(() => {
      const panel = this.panel().nativeElement;
      trap = this.traps.create(panel);
      // On the panel itself: a screen reader says its name, and Tab goes to 回名單.
      panel.focus();
      void this.start();
    });
    inject(DestroyRef).onDestroy(() => {
      this.gone = true;
      this.stop();
      this.scroll.disable();
      trap?.destroy();
      if (before instanceof HTMLElement) before.focus();
    });
  }

  protected close(how: 'back' | 'search' = 'back'): void {
    this.closed.emit(how);
  }

  /** A press on the dimmed page around the box (a wide screen) closes it; the keyboard has Esc. */
  protected outside(event: Event): void {
    if (event.target === event.currentTarget) this.close();
  }

  /** Esc closes the panel, unless a dialog over it has just taken the key for itself. */
  protected escape(event: Event): void {
    if (!event.defaultPrevented) this.close();
  }

  /** The tab went out of sight: the camera is let go, and taken again when it is back. */
  protected visibility(): void {
    if (this.document.visibilityState === 'hidden') this.stop();
    else if (!this.stream && this.camera() !== 'off') void this.start();
  }

  private async start(): Promise<void> {
    const round = ++this.round;
    this.camera.set('starting');
    let stream: MediaStream | null = null;
    try {
      stream = await this.cameras.open();
      this.read ??= await this.reader.load();
    } catch {
      if (stream) this.cameras.close(stream);
      if (round === this.round && !this.gone) this.camera.set('off');
      return;
    }
    const video = this.video()?.nativeElement;
    if (round !== this.round || this.gone || !video) {
      this.cameras.close(stream);
      return;
    }
    this.stream = stream;
    video.srcObject = stream;
    // Muted and inline, so a phone plays it without a tap; a refusal only leaves the picture still.
    void video.play().catch(() => undefined);
    this.camera.set('on');
    this.wait();
  }

  private stop(): void {
    this.round++;
    clearTimeout(this.timer);
    if (this.stream) this.cameras.close(this.stream);
    this.stream = null;
    const video = this.video()?.nativeElement;
    if (video) video.srcObject = null;
  }

  private wait(): void {
    this.timer = setTimeout(() => void this.look(), SCAN_EVERY_MS);
  }

  private async look(): Promise<void> {
    const round = this.round;
    const video = this.video()?.nativeElement;
    if (!this.stream || !this.read || !video) return;
    let text: string | null = null;
    try {
      text = await this.read(video);
    } catch {
      // This picture could not be read; the next one may.
    }
    if (round !== this.round) return;
    if (text) await this.seen(text);
    if (round === this.round) this.wait();
  }

  private async seen(text: string): Promise<void> {
    const now = Date.now();
    const same = text === this.lastText && now - this.lastAt < SAME_CODE_MS;
    this.lastText = text;
    this.lastAt = now;
    if (same) return;
    const code = checkinCodeOf(text);
    if (!code) {
      this.show({ kind: 'not-code' });
      return;
    }
    const round = this.round;
    try {
      const registration = await this.events.registrationByCheckinCode(code);
      if (round !== this.round) return;
      if (registration.eventId === this.eventId()) {
        this.show({ kind: 'hit', registration }, code);
      } else {
        this.show({ kind: 'other', registration });
      }
    } catch (err) {
      if (round !== this.round) return;
      if (err instanceof ConnectError && err.code === Code.NotFound) {
        this.show({ kind: 'not-found' });
      } else {
        this.show({ kind: 'failed', reason: loadErrorReason(err) });
        // Not answered: the same code is asked again on the next look.
        this.lastText = '';
      }
    }
  }

  private show(result: ScanResult, code = ''): void {
    this.result.set(result);
    this.found.emit(result.kind === 'hit' ? { registration: result.registration, code } : null);
  }
}
