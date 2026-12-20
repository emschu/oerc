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

import "sync"

// SuppressedFailures describes failures omitted from an event log group.
type SuppressedFailures struct {
	Count int
	Last  string
}

type failureGroup struct {
	logged     int
	suppressed int
	last       string
}

// Sampler keeps only a bounded number of failures for each group and
// aggregates the remainder.
type Sampler struct {
	mu     sync.Mutex
	limit  int
	groups map[string]*failureGroup
}

// NewSampler creates a failure sampler with the given per-group limit.
func NewSampler(limit int) *Sampler {
	if limit < 1 {
		limit = 1
	}
	return &Sampler{limit: limit, groups: make(map[string]*failureGroup)}
}

// Allow records a failure and reports whether it should be logged in full.
func (s *Sampler) Allow(group, message string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.groups[group]
	if state == nil {
		state = &failureGroup{}
		s.groups[group] = state
	}
	if state.logged < s.limit {
		state.logged++
		return true
	}
	state.suppressed++
	state.last = message
	return false
}

// TakeSuppressed returns and clears the aggregated failures of all groups.
func (s *Sampler) TakeSuppressed() map[string]SuppressedFailures {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make(map[string]SuppressedFailures, len(s.groups))
	for group, state := range s.groups {
		if state.suppressed > 0 {
			result[group] = SuppressedFailures{Count: state.suppressed, Last: state.last}
		}
	}
	s.groups = make(map[string]*failureGroup)
	return result
}
