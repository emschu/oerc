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
import {AbstractReadMoreComponent} from './AbstractReadMoreComponent';
import {ReadMorePipe} from './read-more.pipe';

class TestReadMoreComponent extends AbstractReadMoreComponent {
}

describe('AbstractReadMoreComponent', () => {
  let component: TestReadMoreComponent;
  let container: HTMLElement;
  let more: HTMLElement;
  let details: HTMLElement;
  let less: HTMLElement;

  beforeEach(() => {
    component = new TestReadMoreComponent();
    const host = document.createElement('div');
    host.innerHTML = new ReadMorePipe().transform('<b>' + 'Lorem ipsum '.repeat(80) + '</b>') ?? '';
    container = host.querySelector('.read-more-container') as HTMLElement;
    more = container.querySelector('.read-more') as HTMLElement;
    details = container.querySelector('.read-more-details') as HTMLElement;
    less = container.querySelector('.read-less') as HTMLElement;
  });

  function click(target: HTMLElement): void {
    target.addEventListener('click', e => component.onReadMore(e));
    target.dispatchEvent(new MouseEvent('click', {bubbles: true}));
  }

  it('reveals the hidden text when the more link is clicked', () => {
    expect(more.closest('b')).toBeNull();
    expect(details.classList.contains('d-hide')).toBeTrue();

    click(more);

    expect(more.classList.contains('d-hide')).toBeTrue();
    expect(details.classList.contains('d-hide')).toBeFalse();
    expect(less.classList.contains('d-hide')).toBeFalse();
  });

  it('hides the text again when the less link is clicked', () => {
    click(more);
    click(less);

    expect(more.classList.contains('d-hide')).toBeFalse();
    expect(details.classList.contains('d-hide')).toBeTrue();
    expect(less.classList.contains('d-hide')).toBeTrue();
  });
});
