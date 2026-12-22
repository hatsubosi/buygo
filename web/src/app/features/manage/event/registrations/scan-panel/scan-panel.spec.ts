import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { UserRefSchema } from '../../../../../core/api/gen/buygo/v1/common_pb';
import { RegistrationSchema } from '../../../../../core/api/gen/buygo/v1/event_pb';
import { EventService } from '../../../../../core/event/event.service';
import { Camera } from '../../../../../core/scan/camera';
import { QrReader } from '../../../../../core/scan/qr-reader';
import { SAME_CODE_MS, SCAN_EVERY_MS, ScanPanelComponent, type ScanFound } from './scan-panel';

const LINK = 'https://buygo.example/checkin/code-1';

const registration = (eventId = 'e1', name = '阿華') =>
  create(RegistrationSchema, {
    id: 'r1',
    eventId,
    eventTitle: eventId === 'e1' ? '週末桌遊聚會' : '年末交換禮物',
    user: create(UserRefSchema, { displayName: name }),
  });

@Component({
  imports: [ScanPanelComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (open()) {
      <app-scan-panel eventId="e1" (found)="found.push($event)" (closed)="closed.push($event)">
        <p id="person">掃到的那張報名</p>
      </app-scan-panel>
    }
  `,
})
class HostComponent {
  readonly open = signal(true);
  readonly found: (ScanFound | null)[] = [];
  readonly closed: string[] = [];
}

async function setup(options: { camera?: 'refused' } = {}) {
  const tracks = [{ stop: vi.fn() }];
  const stream = { getTracks: () => tracks } as unknown as MediaStream;
  const camera = {
    open:
      options.camera === 'refused'
        ? vi.fn().mockRejectedValue(new Error('NotAllowedError'))
        : vi.fn().mockResolvedValue(stream),
    close: vi.fn(),
  };
  /** What the camera sees on each look; null is no code. */
  const read = vi.fn<() => Promise<string | null>>().mockResolvedValue(null);
  const reader = { load: vi.fn().mockResolvedValue(read) };
  const events = { registrationByCheckinCode: vi.fn().mockResolvedValue(registration()) };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: Camera, useValue: camera },
      { provide: QrReader, useValue: reader },
      { provide: EventService, useValue: events },
    ],
  });
  const fixture = TestBed.createComponent(HostComponent);
  fixture.detectChanges();
  // The camera opens after the first render, then the reader is loaded.
  await vi.advanceTimersByTimeAsync(0);
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const finder = () => el.querySelector('[data-testid="scan-finder"]') as HTMLElement;
  const tip = () => el.querySelector('[data-testid="scan-tip"]')?.textContent?.trim();
  const result = () =>
    el.querySelector('[data-testid="scan-result"]')?.getAttribute('data-result') ?? '';
  /** Lets the panel look at the camera once more. */
  const look = async () => {
    await vi.advanceTimersByTimeAsync(SCAN_EVERY_MS);
    fixture.detectChanges();
  };
  const button = (text: string) =>
    Array.from(el.querySelectorAll<HTMLElement>('button, a')).find(
      (b) => b.textContent?.trim() === text,
    );
  return {
    fixture,
    host: fixture.componentInstance,
    el,
    camera,
    stream,
    reader,
    read,
    events,
    finder,
    tip,
    result,
    look,
    button,
  };
}

describe('ScanPanelComponent', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    // jsdom has no media playback.
    vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue();
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('turns the camera on and says where to hold the code', async () => {
    const { el, camera, stream, reader, finder, tip, result } = await setup();
    expect(camera.open).toHaveBeenCalledTimes(1);
    expect(reader.load).toHaveBeenCalledTimes(1);
    expect(finder().getAttribute('data-camera')).toBe('on');
    expect((el.querySelector('video') as HTMLVideoElement).srcObject).toBe(stream);
    expect(tip()).toBe('把報到碼對準框內');
    expect(result()).toBe('none');
    expect(el.textContent).toContain(
      '相機會一直開著。掃到誰，下面就換成誰的報名，直接在這裡登記出席與收款。',
    );
    expect(el.querySelector('#person')).toBeNull();
    const panel = el.querySelector('[role="dialog"]');
    expect(panel?.getAttribute('aria-modal')).toBe('true');
    expect(el.querySelector(`#${panel?.getAttribute('aria-labelledby')}`)?.textContent).toBe(
      '掃報到碼',
    );
  });

  it('shows whoever was scanned, and hands the registration and its code to the page', async () => {
    const { host, el, read, events, tip, result, look } = await setup();
    read.mockResolvedValue(LINK);
    await look();
    expect(events.registrationByCheckinCode).toHaveBeenCalledWith('code-1');
    expect(host.found).toEqual([{ registration: registration(), code: 'code-1' }]);
    expect(result()).toBe('hit');
    expect(tip()).toBe('掃到了：阿華');
    expect(el.querySelector('#person')).not.toBeNull();
    expect(el.textContent).toContain('掃下一個人的碼，會直接換成他');
    expect(el.querySelector('.finder--hit')).not.toBeNull();
  });

  it('names a scanned walk-in by the typed name, or 現場報名 once cleared', async () => {
    for (const [walkInName, shown] of [
      ['小安', '小安'],
      ['', '現場報名'],
    ]) {
      TestBed.resetTestingModule();
      const r = registration();
      r.user = undefined;
      r.walkIn = true;
      r.walkInName = walkInName;
      const { read, events, tip, look } = await setup();
      events.registrationByCheckinCode.mockResolvedValue(r);
      read.mockResolvedValue(LINK);
      await look();
      expect(tip()).toBe(`掃到了：${shown}`);
    }
  });

  it('does not look a code up again while it stays in view, and does once it came back', async () => {
    const { host, read, events, look } = await setup();
    read.mockResolvedValue(LINK);
    for (let i = 0; i < 5; i++) await look();
    expect(events.registrationByCheckinCode).toHaveBeenCalledTimes(1);
    expect(host.found).toHaveLength(1);
    // Taken away for longer than the wait, then shown again: read anew, as they are now.
    read.mockResolvedValue(null);
    await vi.advanceTimersByTimeAsync(SAME_CODE_MS);
    read.mockResolvedValue(LINK);
    await look();
    expect(events.registrationByCheckinCode).toHaveBeenCalledTimes(2);
    expect(host.found).toHaveLength(2);
  });

  it('says so when the code is not a 報到 QR, without asking the server', async () => {
    const { host, el, read, events, tip, result, look } = await setup();
    read.mockResolvedValue('https://example.com/hello');
    await look();
    expect(events.registrationByCheckinCode).not.toHaveBeenCalled();
    expect(result()).toBe('not-code');
    expect(tip()).toBe('這不是報到碼');
    expect(el.querySelector('ui-alert')?.textContent).toContain(
      '請對方打開活動頁的報到碼再掃一次。',
    );
    expect(host.found).toEqual([null]);
  });

  it('says the same for no such registration and for one this manager may not see', async () => {
    const { host, el, read, events, finder, result, look } = await setup();
    events.registrationByCheckinCode.mockRejectedValue(new ConnectError('x', Code.NotFound));
    read.mockResolvedValue(LINK);
    await look();
    expect(result()).toBe('not-found');
    const alert = el.querySelector('ui-alert');
    expect(alert?.querySelector('strong')?.textContent).toBe(
      '找不到這筆報名，或你不是這個活動的主辦人或管理員',
    );
    expect(alert?.textContent).toContain('相機還開著，接著掃下一個人就好。');
    expect(finder().getAttribute('data-camera')).toBe('on');
    expect(host.found).toEqual([null]);
  });

  it('names the other event and links to its list, and records nothing here', async () => {
    const { host, el, read, events, result, look, button } = await setup();
    events.registrationByCheckinCode.mockResolvedValue(registration('e2'));
    read.mockResolvedValue(LINK);
    await look();
    expect(result()).toBe('other');
    expect(el.querySelector('ui-alert strong')?.textContent).toBe(
      '這筆報名是「年末交換禮物」的，不是這個活動',
    );
    expect(button('開啟「年末交換禮物」的名單')?.getAttribute('href')).toBe(
      '/manage/e/e2/registrations',
    );
    expect(el.querySelector('#person')).toBeNull();
    expect(host.found).toEqual([null]);
  });

  it('asks again on the next look when the lookup itself failed', async () => {
    const { el, read, events, result, look } = await setup();
    events.registrationByCheckinCode.mockRejectedValueOnce(new ConnectError('x', Code.Unavailable));
    read.mockResolvedValue(LINK);
    await look();
    expect(result()).toBe('failed');
    expect(el.querySelector('ui-alert strong')?.textContent).toBe('讀取失敗');
    await look();
    expect(events.registrationByCheckinCode).toHaveBeenCalledTimes(2);
    expect(result()).toBe('hit');
  });

  it('keeps looking after a picture that could not be read', async () => {
    const { read, result, look } = await setup();
    read.mockRejectedValueOnce(new Error('InvalidStateError'));
    await look();
    read.mockResolvedValue(LINK);
    await look();
    expect(result()).toBe('hit');
  });

  it('offers the search instead when the camera cannot be used', async () => {
    const { host, el, reader, finder, tip, button } = await setup({ camera: 'refused' });
    expect(finder().getAttribute('data-camera')).toBe('off');
    expect(el.querySelector('video')).toBeNull();
    expect(tip()).toBe('開不了相機。請在瀏覽器允許這個網站使用相機，再按一次「掃報到碼」。');
    expect(reader.load).not.toHaveBeenCalled();
    expect(el.querySelector('ui-alert strong')?.textContent).toBe('也可以不用掃');
    expect(el.querySelector('ui-alert')?.textContent).toContain(
      '回名單用姓名或聯絡方式搜尋，一樣能登記出席。',
    );
    button('回名單搜尋')?.click();
    expect(host.closed).toEqual(['search']);
  });

  it('closes on 回名單, on the dimmed page and on Esc, unless a dialog took the key', async () => {
    const { host, el, button } = await setup();
    button('回名單')?.click();
    (el.querySelector('app-scan-panel') as HTMLElement).click();
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    expect(host.closed).toEqual(['back', 'back', 'back']);
    const taken = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true });
    taken.preventDefault();
    document.dispatchEvent(taken);
    expect(host.closed).toHaveLength(3);
  });

  it('turns the camera off when it goes away, and stops looking', async () => {
    const { fixture, host, camera, stream, read, look } = await setup();
    host.open.set(false);
    fixture.detectChanges();
    expect(camera.close).toHaveBeenCalledWith(stream);
    read.mockClear();
    await look();
    expect(read).not.toHaveBeenCalled();
  });

  it('keeps the page under it from scrolling, and the keyboard inside, until it closes', async () => {
    // A test page has nothing to scroll; this one is made taller than the window.
    const root = document.documentElement;
    Object.defineProperty(root, 'scrollHeight', { configurable: true, get: () => 5000 });
    const opener = document.createElement('button');
    document.body.append(opener);
    opener.focus();
    try {
      const { fixture, host, el } = await setup();
      expect(root.classList.contains('cdk-global-scrollblock')).toBe(true);
      expect(document.activeElement).toBe(el.querySelector('[role="dialog"]'));
      host.open.set(false);
      fixture.detectChanges();
      expect(root.classList.contains('cdk-global-scrollblock')).toBe(false);
      expect(document.activeElement).toBe(opener);
    } finally {
      delete (root as { scrollHeight?: number }).scrollHeight;
      opener.remove();
    }
  });

  it('lets the camera go while the tab is hidden, and takes it again after', async () => {
    const { fixture, camera, stream, finder } = await setup();
    const state = vi.spyOn(document, 'visibilityState', 'get');
    state.mockReturnValue('hidden');
    document.dispatchEvent(new Event('visibilitychange'));
    expect(camera.close).toHaveBeenCalledWith(stream);
    state.mockReturnValue('visible');
    document.dispatchEvent(new Event('visibilitychange'));
    await vi.advanceTimersByTimeAsync(0);
    fixture.detectChanges();
    expect(camera.open).toHaveBeenCalledTimes(2);
    expect(finder().getAttribute('data-camera')).toBe('on');
    state.mockRestore();
  });

  it('closes a camera that only opened after the panel was gone', async () => {
    let grant: (stream: MediaStream) => void = () => undefined;
    const late = new Promise<MediaStream>((resolve) => (grant = resolve));
    const stream = { getTracks: () => [] } as unknown as MediaStream;
    const camera = { open: vi.fn().mockReturnValue(late), close: vi.fn() };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: Camera, useValue: camera },
        { provide: QrReader, useValue: { load: vi.fn().mockResolvedValue(vi.fn()) } },
        { provide: EventService, useValue: {} },
      ],
    });
    const fixture = TestBed.createComponent(HostComponent);
    fixture.detectChanges();
    await vi.advanceTimersByTimeAsync(0);
    fixture.componentInstance.open.set(false);
    fixture.detectChanges();
    grant(stream);
    await vi.advanceTimersByTimeAsync(0);
    expect(camera.close).toHaveBeenCalledWith(stream);
  });
});
