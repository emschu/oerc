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
// You should have received a copy of the GNU Affero General Public License
// along with this program.
// If not, see <https://www.gnu.org/licenses/>.

package logging

import (
	"net/url"
	"regexp"
	"strings"
)

var urlMatcher = regexp.MustCompile(`https?://[^\s"'<>]+`)

// SanitizeText removes credentials and query or fragment data from URLs found
// in a log message so logs remain safe to share.
func SanitizeText(text string) string {
	return urlMatcher.ReplaceAllStringFunc(text, SanitizeURL)
}

// SanitizeURL retains only scheme, host, and path. User information, query
// parameters, and fragments are discarded.
func SanitizeURL(raw string) string {
	trimmed := raw
	suffix := ""
	for len(trimmed) > 0 {
		last := trimmed[len(trimmed)-1]
		if last == '.' || last == ',' || last == ';' || last == ')' || last == ']' {
			suffix = string(last) + suffix
			trimmed = trimmed[:len(trimmed)-1]
			continue
		}
		break
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		if index := strings.IndexAny(trimmed, "?#"); index >= 0 {
			trimmed = trimmed[:index]
		}
		return trimmed + suffix
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	parsed.Fragment = ""
	return parsed.String() + suffix
}
