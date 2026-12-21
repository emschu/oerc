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
import {Pipe, PipeTransform} from '@angular/core';
import {splitHtmlAtVisibleLength} from './html-truncate.util';

@Pipe({
  name: 'readMore',
  standalone: true
})
export class ReadMorePipe implements PipeTransform {

  private maxCharsVisible = 750;

  transform(value: string | undefined, ...args: any[]): string | undefined {
    if (!value) {
      return value;
    }
    const {preview, remainder} = splitHtmlAtVisibleLength(value.toString(), this.maxCharsVisible);
    if (!remainder) {
      return value;
    }
    // The toggle links are siblings of the text, never children of an inline
    // element from the description, so the click handler always finds them.
    let output = '<div class="read-more-container d-inline-block">';
    output += '<div class="read-more-preview d-inline">' + preview + '</div>';
    output += '<a class="read-more btn btn-link btn-sm">... More</a>';
    output += '<div class="read-more-details d-inline d-hide">' + remainder + '</div>';
    output += ' <a class="read-less btn btn-link btn-sm d-hide">Show Less</a>';
    output += '</div>';
    return output;
  }
}
