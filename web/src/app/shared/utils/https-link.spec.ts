import { FormControl } from '@angular/forms';
import { httpsLink, isHttpsLink, MAX_LINK_CHARS } from './https-link';

const host = (n: number) => 'https://a.example/' + 'x'.repeat(n - 'https://a.example/'.length);

describe('isHttpsLink', () => {
  const cases: [string, string, boolean][] = [
    ['plain https', 'https://a.example/x', true],
    ['upper-case scheme and host (Go lower-cases the scheme)', 'HTTPS://A.example', true],
    ['port and query', 'https://a.example:8443/p?q=1#f', true],
    ['IPv6 host', 'https://[::1]:8443/', true],
    ['user info with a host', 'https://u@a.example/', true],
    ['http', 'http://a.example', false],
    ['other scheme', 'ftp://a', false],
    ['javascript', 'javascript:alert(1)', false],
    ['no scheme', 'a.example', false],
    ['scheme only', 'https://', false],
    ['empty host, a path', 'https:///x', false],
    ['port only', 'https://:8080/x', false],
    ['user info only', 'https://u@/x', false],
    ['leading space', ' https://a.example', false],
    ['space in the path', 'https://a.example/ x', false],
    ['space in the host', 'https://a b.example', false],
    ['newline', 'https://a.example/\n', false],
    ['2,000 characters', host(2000), true],
    ['2,001 characters', host(2001), false],
    ['2,000 characters with one outside the BMP', host(1999) + '\u{1F600}', true],
    ['2,001 characters with one outside the BMP', host(2000) + '\u{1F600}', false],
    ['empty', '', false],
  ];
  for (const [name, link, ok] of cases) {
    it(`${ok ? 'accepts' : 'rejects'} ${name}`, () => {
      expect(isHttpsLink(link)).toBe(ok);
    });
  }

  it('counts characters, not UTF-16 units', () => {
    const link = host(1999) + '\u{1F600}';
    expect(link.length).toBe(2000 + 1);
    expect([...link].length).toBe(MAX_LINK_CHARS);
  });
});

describe('httpsLink validator', () => {
  it('lets an empty field through and ignores spaces around a link', () => {
    expect(httpsLink(new FormControl(''))).toBeNull();
    expect(httpsLink(new FormControl('   '))).toBeNull();
    expect(httpsLink(new FormControl('  https://a.example/x  '))).toBeNull();
  });

  it('reports url for a wrong link and maxlength for a long one', () => {
    expect(httpsLink(new FormControl('http://a.example'))).toEqual({ url: true });
    expect(httpsLink(new FormControl('https://'))).toEqual({ url: true });
    expect(httpsLink(new FormControl(host(2001)))).toEqual({
      maxlength: { requiredLength: 2000, actualLength: 2001 },
    });
  });
});
