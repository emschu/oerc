/*
 * oerc, alias oer-collector
 * Copyright (C) 2021-2026 emschu[aet]mailbox.org
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as
 * published by the Free Software Foundation, either version 3 of the
 * License, or (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public
 * License along with this program.
 * If not, see <https://www.gnu.org/licenses/>.
 */
import { ReadMorePipe } from './read-more.pipe';
import { SearchPipe } from './search.pipe';

function render(markup: string): HTMLElement {
  const host = document.createElement('div');
  host.innerHTML = markup;
  return host;
}

describe('ReadMorePipe', () => {
  const pipe = new ReadMorePipe();

  it('create an instance', () => {
    expect(pipe).toBeTruthy();
  });

  it('leaves short and empty texts untouched', () => {
    expect(pipe.transform('short <b>text</b>')).toBe('short <b>text</b>');
    expect(pipe.transform(undefined)).toBeUndefined();
  });

  it('splits long plain text into preview and hidden details', () => {
    const host = render(pipe.transform('word '.repeat(200)) ?? '');
    const container = host.querySelector('.read-more-container') as HTMLElement;
    const details = container.querySelector('.read-more-details') as HTMLElement;

    expect(container).toBeTruthy();
    expect(container.querySelector('.read-more')).toBeTruthy();
    expect(container.querySelector('.read-less')).toBeTruthy();
    expect(details.classList.contains('d-hide')).toBeTrue();
    expect(details.textContent?.trim().length).toBeGreaterThan(0);
  });

  it('does not place the toggle link inside a bold element at the cut', () => {
    const html = '<b>' + 'fett '.repeat(200) + '</b>normaler text';
    const result = pipe.transform(html) ?? '';
    const host = render(result);
    const more = host.querySelector('.read-more') as HTMLElement;

    expect(more).toBeTruthy();
    expect(more.closest('b')).toBeNull();
    expect(host.querySelector('.read-more-preview b')).toBeTruthy();
    expect(host.querySelector('.read-more-details b')).toBeTruthy();
    expect(result.indexOf('</b>')).toBeLessThan(result.indexOf('class="read-more btn'));
  });

  it('does not split html entities', () => {
    const result = pipe.transform('a'.repeat(748) + '&amp;' + 'b'.repeat(100)) ?? '';
    const preview = result.split('class="read-more-preview d-inline">')[1].split('</div>')[0];

    expect(preview.endsWith('&amp;b')).toBeTrue();
    expect(result).toContain('&amp;');
  });

  it('does not split tags and keeps their attributes in both parts', () => {
    const result = pipe.transform('<b class="marker">' + 'bold text '.repeat(200)) ?? '';
    const host = render(result);

    expect(host.querySelector('.read-more-preview b.marker')).toBeTruthy();
    expect(host.querySelector('.read-more-details b.marker')).toBeTruthy();
    expect(host.querySelector('.read-more')?.closest('b')).toBeNull();
  });

  it('balances keyword spans inserted before the split', () => {
    const highlighted = new SearchPipe().transform('<b>' + 'more text '.repeat(100) + '</b>', 'more');
    const host = render(pipe.transform(highlighted) ?? '');
    const more = host.querySelector('.read-more') as HTMLElement;

    expect(host.querySelectorAll('.keyword-search').length).toBeGreaterThan(0);
    expect(more.closest('.keyword-search')).toBeNull();
    expect(more.closest('b')).toBeNull();
  });
});
