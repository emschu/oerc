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

/** Tags without children, therefore never left open by a split. */
const VOID_TAGS = new Set([
  'area', 'base', 'br', 'col', 'embed', 'hr', 'img', 'input',
  'link', 'meta', 'param', 'source', 'track', 'wbr'
]);

/** Maximum distance between the cut position and the last balanced cut. */
const MAX_CLEAN_CUT_GAP = 100;

interface OpenTag {
  name: string;
  markup: string;
}

interface HtmlToken {
  end: number;
  visibleLength: number;
  type: 'tag' | 'comment' | 'entity' | 'text';
  name?: string;
  closing?: boolean;
  selfClosing?: boolean;
  markup?: string;
}

export interface HtmlSplit {
  preview: string;
  remainder: string;
}

/**
 * Reads one HTML token (tag, comment, entity or single text character).
 */
function readToken(html: string, start: number): HtmlToken {
  const character = html[start];

  if (character === '<') {
    if (html.startsWith('<!--', start)) {
      const commentEnd = html.indexOf('-->', start + 4);
      return {
        end: commentEnd < 0 ? html.length : commentEnd + 3,
        visibleLength: 0,
        type: 'comment'
      };
    }
    // A '>' inside a quoted attribute value is not the end of the tag.
    let index = start + 1;
    let quote = '';
    for (; index < html.length; index++) {
      const current = html[index];
      if (quote) {
        if (current === quote) {
          quote = '';
        }
      } else if (current === '"' || current === "'") {
        quote = current;
      } else if (current === '>') {
        break;
      }
    }
    const end = index < html.length ? index + 1 : html.length;
    const markup = html.slice(start, end);
    const nameMatch = markup.match(/^<\s*\/?\s*([a-zA-Z][\w:-]*)/);
    const name = nameMatch ? nameMatch[1].toLowerCase() : '';
    return {
      end,
      visibleLength: 0,
      type: 'tag',
      name,
      markup,
      closing: /^<\s*\//.test(markup),
      selfClosing: /\/\s*>$/.test(markup) || VOID_TAGS.has(name)
    };
  }

  if (character === '&') {
    const entity = html.slice(start).match(/^&(?:#[0-9]+|#[xX][0-9a-fA-F]+|[a-zA-Z][a-zA-Z0-9]+);/);
    if (entity) {
      return {end: start + entity[0].length, visibleLength: 1, type: 'entity'};
    }
  }

  return {end: start + 1, visibleLength: 1, type: 'text'};
}

/**
 * Splits an HTML string after `limit` visible characters without cutting a tag,
 * comment or entity in half. Both returned fragments contain balanced markup:
 * tags left open at the cut are closed in the preview and re-opened in the
 * remainder. This keeps an inserted toggle link outside inline elements like
 * `<b>` (where a click cannot reach the hidden text) and outside keyword spans.
 */
export function splitHtmlAtVisibleLength(html: string, limit: number): HtmlSplit {
  if (!html || limit <= 0) {
    return {preview: '', remainder: html};
  }

  const openTags: OpenTag[] = [];
  let visibleLength = 0;
  let cutIndex = 0;
  let lastBalancedCut = -1;
  let index = 0;

  while (index < html.length && visibleLength < limit) {
    const token = readToken(html, index);
    index = token.end;
    visibleLength += token.visibleLength;

    if (token.type === 'tag' && token.name) {
      if (token.closing) {
        for (let i = openTags.length - 1; i >= 0; i--) {
          if (openTags[i].name === token.name) {
            openTags.splice(i, 1);
            break;
          }
        }
      } else if (!token.selfClosing) {
        openTags.push({name: token.name, markup: token.markup ?? `<${token.name}>`});
      }
    }

    cutIndex = index;
    if (openTags.length === 0) {
      lastBalancedCut = index;
    }
  }

  // Prefer a position where all tags are closed, as long as it is not
  // noticeably shorter than the requested length. Otherwise balance the
  // tags explicitly at the cut.
  if (lastBalancedCut >= 0 && cutIndex - lastBalancedCut <= MAX_CLEAN_CUT_GAP) {
    return {
      preview: html.slice(0, lastBalancedCut),
      remainder: html.slice(lastBalancedCut)
    };
  }

  return {
    preview: html.slice(0, cutIndex) + openTags.map(tag => `</${tag.name}>`).reverse().join(''),
    remainder: openTags.map(tag => tag.markup).join('') + html.slice(cutIndex)
  };
}
