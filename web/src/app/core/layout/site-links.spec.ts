import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { SiteLinks, SOURCE_URL } from './site-links';

describe('SiteLinks', () => {
  it('links to the privacy policy, the terms and the source code', () => {
    TestBed.configureTestingModule({ providers: [provideRouter([])] });
    const fixture = TestBed.createComponent(SiteLinks);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;

    const links = [...el.querySelectorAll('a')].map((a) => [a.textContent, a.getAttribute('href')]);
    expect(links).toEqual([
      ['隱私權政策', '/privacy'],
      ['服務條款', '/terms'],
      ['原始碼', SOURCE_URL],
    ]);
    expect(SOURCE_URL).toMatch(/^https:\/\//);
    const source = el.querySelector<HTMLAnchorElement>(`a[href="${SOURCE_URL}"]`);
    expect(source?.target).toBe('_blank');
    expect(source?.rel).toBe('noopener noreferrer');
  });
});
