import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Title } from '@angular/platform-browser';
import { provideRouter, Router, type Routes, RouterOutlet, TitleStrategy } from '@angular/router';
import { routes } from '../../app.routes';
import { MANAGER_ROUTES } from '../../features/manage/manage.routes';
import { PageTitle, pageSubject } from './page-title';

const name = signal<string | undefined>(undefined);

@Component({ template: '' })
class ShopPageComponent {
  constructor() {
    pageSubject(() => name(), { alone: true });
  }
}
@Component({ template: '' })
class OrderPageComponent {
  constructor() {
    pageSubject(() => name());
  }
}
@Component({ template: '' })
class PlainComponent {}
@Component({ imports: [RouterOutlet], template: '<router-outlet />' })
class HostComponent {}

describe('PageTitle', () => {
  it('says the page, then what it is about', async () => {
    name.set(undefined);
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          { path: 'shop', title: '團購', component: ShopPageComponent },
          { path: 'order', title: '我的訂單', component: OrderPageComponent },
          { path: 'me', title: '個人', component: PlainComponent },
        ]),
        { provide: TitleStrategy, useExisting: PageTitle },
      ],
    });
    const fixture = TestBed.createComponent(HostComponent);
    const title = async (url?: string) => {
      if (url) await TestBed.inject(Router).navigateByUrl(url);
      await fixture.whenStable();
      TestBed.tick();
      return TestBed.inject(Title).getTitle();
    };
    expect(await title('/shop')).toBe('團購・BuyGo');
    name.set('日本代購');
    expect(await title()).toBe('日本代購・BuyGo');
    expect(await title('/order')).toBe('我的訂單・日本代購・BuyGo');
    expect(await title('/me')).toBe('個人・BuyGo');
  });

  it('has a name for every page', () => {
    const missing: string[] = [];
    const walk = (list: Routes, base: string) => {
      for (const r of list) {
        const here = `${base}/${r.path}`;
        if (r.children) walk(r.children, here);
        else if ((r.component || r.loadComponent) && !r.title) missing.push(here);
      }
    };
    walk(routes, '');
    walk(MANAGER_ROUTES, '/manage');
    expect(missing.filter((p) => !p.includes('/dev/'))).toEqual([]);
  });
});
