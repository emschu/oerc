// oerc, alias oer-collector
// Copyright (C) 2021-2026 emschu[aet]mailbox.org
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as
// published by the Free Software Foundation, either version 3 of the
// License, or (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public
// License along with this program.
// If not, see <https://www.gnu.org/licenses/>.

package model

import (
	"crypto/md5"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/microcosm-cc/bluemonday"
)

var (
	newLineMatcher  = regexp.MustCompile(`\r?\n+`)
	tabMatcher      = regexp.MustCompile(`\t+`)
	wsMatcher       = regexp.MustCompile(`\s+`)
	sanitizerPolicy = bluemonday.UGCPolicy()
)

// SanitizeContent removes potentially dangerous HTML from user-supplied text.
func SanitizeContent(content *string) string {
	return sanitizerPolicy.Sanitize(*content)
}

// cleanTextEncoding removes byte sequences that are invalid in UTF-8 text
// columns (invalid UTF-8 and NUL bytes).
func cleanTextEncoding(rawString string) string {
	res := strings.ToValidUTF8(rawString, "")
	return strings.ReplaceAll(res, "\x00", "")
}

// TrimAndSanitizeString normalizes whitespace and sanitizes a string.
func TrimAndSanitizeString(rawString string) string {
	res := cleanTextEncoding(rawString)
	res = newLineMatcher.ReplaceAllString(res, "")
	res = tabMatcher.ReplaceAllString(res, "")
	res = wsMatcher.ReplaceAllString(res, " ")
	res = SanitizeContent(&res)
	return strings.TrimSpace(res)
}

func TrimAndSanitizeStringWithNewLines(rawString string) string {
	res := cleanTextEncoding(rawString)
	res = tabMatcher.ReplaceAllString(res, "")
	res = wsMatcher.ReplaceAllString(res, " ")
	res = SanitizeContent(&res)
	return strings.TrimSpace(res)
}

// BuildHash builds a hash of the given string parts.
func BuildHash(in []string) string {
	return fmt.Sprintf("%x", md5.Sum([]byte(strings.Join(in, ":"))))
}

// dateTimeLayouts contains the RFC3339 and database-specific layouts accepted by ParseDate.
var dateTimeLayouts = []string{
	time.RFC3339,
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999-07",
	"2006-01-02 15:04:05",
}

// ParseDate parses a date-time string in one of the accepted layouts. The
// boolean result reports a parse failure; strings without a time zone are
// interpreted in the given location.
func ParseDate(datetimeStr string, location *time.Location) (time.Time, bool) {
	for _, layout := range dateTimeLayouts {
		var candidate time.Time
		var err error
		if layout == time.RFC3339 {
			candidate, err = time.Parse(layout, datetimeStr)
		} else {
			candidate, err = time.ParseInLocation(layout, datetimeStr, location)
		}
		if err == nil && !candidate.IsZero() {
			return candidate.In(location), false
		}
	}
	return time.Time{}, true
}

// ChunkStringSlice splits a slice into chunks of at most size elements.
func ChunkStringSlice(slice []string, size int) [][]string {
	var chunks [][]string
	if size <= 0 || len(slice) == 0 {
		return chunks
	}
	for len(slice) > 0 {
		n := size
		if len(slice) < n {
			n = len(slice)
		}
		chunks = append(chunks, append([]string(nil), slice[:n]...))
		slice = slice[n:]
	}
	return chunks
}
