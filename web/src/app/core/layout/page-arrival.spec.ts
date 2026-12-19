import { Component, CUSTOM_ELEMENTS_SCHEMA, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Location } from '@angular/common';
import { provideRouter, Router, RouterOutlet } from '@angular/router';
import { PageArrival } from './page-arrival';

const loaded = signal(true);

@Component({
  selector: 'app-list',
  template: `@if (loaded()) {
      <h1>清單</h1>
    } @else {
      <ui-skeleton />
    }
    <a href="#">連結</a><button>鈕</button>`,
  schemas: [CUSTOM_ELEMENTS_SCHEMA],
})
class ListPageComponent {
  protected readonly loaded = loaded;
}

@Component({ selector: 'app-detail', template: `<h1>內頁</h1>` })
class DetailPageComponent {}

@Component({
  imports: [RouterOutlet],
  selector: 'app-frame',
  template: `<h1>團名</h1>
    <router-outlet />`,
})
class FrameComponent {}

@Component({ selector: 'app-tab', template: `<h2>訂單</h2>` })
class TabPageComponent {}

@Component({ selector: 'app-bare', template: `<p>找不到</p>` })
class BarePageComponent {}

@Component({ imports: [RouterOutlet], template: `<button id="nav">導覽</button><router-outlet />` })
class HostComponent {}

async function setup() {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([
        { path: 'list', component: ListPageComponent },
        { path: 'detail', component: DetailPageComponent },
        {
          path: 'frame',
          component: FrameComponent,
          children: [{ path: 'tab', component: TabPageComponent }],
        },
        { path: 'bare', component: BarePageComponent },
      ]),
    ],
  });
  const fixture = TestBed.createComponent(HostComponent);
  document.body.append(fixture.nativeElement);
  TestBed.inject(PageArrival).start();
  const router = TestBed.inject(Router);
  router.setUpLocationChangeListener();
  const settle = async () => {
    fixture.detectChanges();
    await vi.advanceTimersByTimeAsync(100);
    fixture.detectChanges();
  };
  const go = async (url: string, extras = {}) => {
    const done = router.navigateByUrl(url, extras);
    await vi.advanceTimersByTimeAsync(0);
    await done;
    await settle();
  };
  return { fixture, el: fixture.nativeElement as HTMLElement, router, go, settle };
}

describe('PageArrival', () => {
  /** What the window is scrolled to, and how far the page can scroll now. */
  let y = 0;
  let reach = 10_000;

  beforeEach(() => {
    vi.useFakeTimers();
    loaded.set(true);
    y = 0;
    reach = 10_000;
    vi.spyOn(window, 'scrollY', 'get').mockImplementation(() => y);
    vi.spyOn(window, 'scrollTo').mockImplementation(((_x: number, top: number) => {
      y = Math.min(top, reach);
    }) as typeof window.scrollTo);
    Element.prototype.checkVisibility ??= () => true;
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    TestBed.resetTestingModule();
  });

  it('leaves the first page alone', async () => {
    const t = await setup();
    y = 300;
    await t.go('/list');
    expect(y).toBe(300);
    expect(document.activeElement).toBe(document.body);
  });

  it('opens the next page at the top with the focus on its heading', async () => {
    const t = await setup();
    await t.go('/list');
    y = 700;
    await t.go('/detail');
    expect(y).toBe(0);
    expect(document.activeElement?.textContent).toBe('內頁');
  });

  it('stops looking once the app is gone', async () => {
    const t = await setup();
    await t.go('/list');
    loaded.set(false);
    TestBed.inject(PageArrival).arrive(700);
    reach = 0;
    await t.settle();
    // Watched by what it does, not by vi.getTimerCount(): jsdom keeps a
    // rendering timer of its own on the shared window, there whenever an
    // earlier spec file left a colour-scheme query alive.
    const scrolls = () => vi.mocked(window.scrollTo).mock.calls.length;
    const looking = scrolls();
    vi.advanceTimersByTime(100);
    expect(scrolls()).toBeGreaterThan(looking);
    TestBed.resetTestingModule();
    const gone = scrolls();
    vi.advanceTimersByTime(10_000);
    expect(scrolls()).toBe(gone);
  });

  it('moves the focus off the link that was followed', async () => {
    const t = await setup();
    await t.go('/list');
    t.el.querySelector<HTMLElement>('#nav')?.focus();
    await t.go('/detail');
    expect(document.activeElement?.textContent).toBe('內頁');
  });

  it("prefers the tab's own heading to the frame's", async () => {
    const t = await setup();
    await t.go('/list');
    await t.go('/frame/tab');
    expect(document.activeElement?.textContent).toBe('訂單');
  });

  it('focuses the page itself when it has no heading', async () => {
    const t = await setup();
    await t.go('/list');
    await t.go('/bare');
    expect(document.activeElement?.tagName).toBe('APP-BARE');
  });

  it('goes back to where the page was left, once it is long enough again', async () => {
    const t = await setup();
    await t.go('/list');
    y = 700;
    await t.go('/detail');
    loaded.set(false);
    reach = 100;
    TestBed.inject(Location).back();
    await vi.advanceTimersByTimeAsync(0);
    await t.settle();
    expect(y).toBe(100);
    loaded.set(true);
    reach = 10_000;
    await t.settle();
    expect(y).toBe(700);
    expect(document.activeElement?.textContent).toBe('清單');
  });

  it('stops moving the page once the user scrolls', async () => {
    const t = await setup();
    await t.go('/list');
    y = 700;
    await t.go('/detail');
    loaded.set(false);
    reach = 100;
    TestBed.inject(Location).back();
    await vi.advanceTimersByTimeAsync(0);
    await t.settle();
    expect(y).toBe(100);
    reach = 10_000;
    window.dispatchEvent(new Event('wheel'));
    y = 250;
    await t.settle();
    expect(y).toBe(250);
  });

  it('leaves the focus where the user put it while the page was loading', async () => {
    const t = await setup();
    await t.go('/detail');
    loaded.set(false);
    await t.go('/list');
    const button = [...t.el.querySelectorAll<HTMLElement>('button')].at(-1);
    button?.focus();
    loaded.set(true);
    await t.settle();
    expect(document.activeElement).toBe(button);
  });

  it('does not count a cleaned-up query as another page', async () => {
    const t = await setup();
    await t.go('/list?error=x');
    y = 300;
    await t.go('/list', { replaceUrl: true });
    expect(y).toBe(300);
    await t.go('/list?view=choose');
    expect(y).toBe(0);
  });
});
