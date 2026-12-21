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
/**
 * this abstract class provides the readmore click-logic used in recommendations and search section.
 * should be used in combination with the {@link ReadMorePipe }
 */
export abstract class AbstractReadMoreComponent {
  /**
   * Toggles the text produced by {@link ReadMorePipe}. Uses class based lookups
   * in the container instead of siblings, because the sanitized HTML may wrap
   * the toggle link in inline elements from the description.
   *
   * @param e a click Event
   */
  onReadMore(e: Event): void {
    const clicked = (e.target as Element | null)?.closest?.('.read-more, .read-less');
    const container = clicked?.closest('.read-more-container');
    if (!clicked || !container) {
      return;
    }
    const expanded = clicked.classList.contains('read-more');
    container.querySelector('.read-more')?.classList.toggle('d-hide', expanded);
    container.querySelector('.read-more-details')?.classList.toggle('d-hide', !expanded);
    container.querySelector('.read-less')?.classList.toggle('d-hide', !expanded);
  }
}
