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
	"reflect"
	"testing"
	"time"
)

func TestBuildHash(t *testing.T) {
	first := BuildHash([]string{"a", "b"})
	second := BuildHash([]string{"a", "b"})
	other := BuildHash([]string{"b", "a"})
	if first != second || first == other {
		t.Fatalf("hash must be stable and order-dependent: %q %q %q", first, second, other)
	}
}

func TestTrimAndSanitizeString(t *testing.T) {
	got := TrimAndSanitizeString("  hello\nworld\t<script>alert(1)</script>  ")
	if got != "helloworld" {
		t.Fatalf("unexpected sanitized string: %q", got)
	}
}

func TestTrimAndSanitizeStringRemovesInvalidTextBytes(t *testing.T) {
	got := TrimAndSanitizeString(" a\x00b\xffc ")
	if got != "abc" {
		t.Fatalf("expected NUL and invalid UTF-8 bytes to be removed, got %q", got)
	}
	got = TrimAndSanitizeStringWithNewLines("a\x00b\xffc")
	if got != "abc" {
		t.Fatalf("expected NUL and invalid UTF-8 bytes to be removed with new lines, got %q", got)
	}
}

func TestParseDate(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	parsed, failed := ParseDate("2026-03-29T12:00:00Z", loc)
	if failed {
		t.Fatal("RFC3339 date must parse")
	}
	if parsed.Location() != loc {
		t.Fatalf("parsed date must be in the configured location, got %v", parsed.Location())
	}
	if _, failed := ParseDate("not a date", loc); !failed {
		t.Fatal("invalid date must be reported as failed")
	}
}

func TestChunkStringSlice(t *testing.T) {
	got := ChunkStringSlice([]string{"a", "b", "c", "d", "e"}, 2)
	want := [][]string{{"a", "b"}, {"c", "d"}, {"e"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected chunks: %v", got)
	}
	if len(ChunkStringSlice([]string{"a"}, 0)) != 0 {
		t.Fatal("zero-size chunking must return no chunks")
	}
}
