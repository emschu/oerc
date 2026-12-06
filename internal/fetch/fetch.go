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

// Package fetch imports program items and TV shows from the configured Sources.
package fetch

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/alitto/pond"
	"github.com/gocolly/colly/v2"

	"github.com/emschu/oerc/internal/config"
	"github.com/emschu/oerc/internal/store"
)

// Window is the span of calendar days a fetch covers.
type Window interface {
	Dates() *[]time.Time
}

// DefaultWindow covers a number of days before and after today.
type DefaultWindow struct {
	DaysInPast   uint
	DaysInFuture uint
	TimeZone     string
}

// SpecificWindow covers an explicit inclusive date range.
type SpecificWindow struct {
	StartDateTime time.Time
	EndDateTime   time.Time
}

// Dates returns the calendar days of the default window.
func (d *DefaultWindow) Dates() *[]time.Time {
	dates := []time.Time{}
	now := time.Now()
	location, err := time.LoadLocation(d.TimeZone)
	if err != nil {
		location = now.Location()
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
	dates = append(dates, today)
	for i := uint(1); i <= d.DaysInFuture; i++ {
		dates = append(dates, today.AddDate(0, 0, int(i)))
	}
	for i := uint(1); i <= d.DaysInPast; i++ {
		dates = append(dates, today.AddDate(0, 0, -int(i)))
	}
	sortDates(dates)
	return &dates
}

// Dates returns the calendar days of the specific window.
func (s *SpecificWindow) Dates() *[]time.Time {
	first, last := s.StartDateTime, s.EndDateTime
	if last.Before(first) {
		first, last = last, first
	}
	firstMidnight := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, first.Location())
	lastMidnight := time.Date(last.Year(), last.Month(), last.Day(), 0, 0, 0, 0, last.Location())
	dates := []time.Time{firstMidnight}
	for current := firstMidnight.AddDate(0, 0, 1); !current.After(lastMidnight); current = current.AddDate(0, 0, 1) {
		dates = append(dates, current)
	}
	return &dates
}

func sortDates(dates []time.Time) {
	for i := 1; i < len(dates); i++ {
		for j := i; j > 0 && dates[j].Before(dates[j-1]); j-- {
			dates[j], dates[j-1] = dates[j-1], dates[j]
		}
	}
}

// NewDefaultWindow builds a window from the configured day counts.
func NewDefaultWindow(cfg config.AppConfig) Window {
	return &DefaultWindow{DaysInPast: cfg.DaysInPast, DaysInFuture: cfg.DaysInFuture, TimeZone: cfg.TimeZone}
}

// NewDefaultWindowPadded widens the default window by paddingDays.
func NewDefaultWindowPadded(cfg config.AppConfig, paddingDays uint) Window {
	past := uint(0)
	if cfg.DaysInPast > paddingDays {
		past = cfg.DaysInPast - paddingDays
	}
	return &DefaultWindow{DaysInPast: past, DaysInFuture: cfg.DaysInFuture + paddingDays, TimeZone: cfg.TimeZone}
}

// NewSpecificWindow builds an explicit window.
func NewSpecificWindow(start, end time.Time) Window {
	return &SpecificWindow{StartDateTime: start, EndDateTime: end}
}

// NewSpecificWindowPadded widens an explicit window by paddingDays.
func NewSpecificWindowPadded(start, end time.Time, paddingDays uint) Window {
	pad := time.Duration(paddingDays) * 24 * time.Hour
	return &SpecificWindow{StartDateTime: start.Add(-pad), EndDateTime: end.Add(pad)}
}

// RunCounters counts the work of a single fetch run. The name distinguishes
// these in-process counters from the persisted status view.
type RunCounters struct {
	TotalRequests   atomic.Uint64
	TotalUpdatedPE  atomic.Uint64
	TotalUpdatedTVS atomic.Uint64
	TotalCreatedPE  atomic.Uint64
	TotalCreatedTVS atomic.Uint64
	TotalSkippedPE  atomic.Uint64
	errors          atomic.Uint64
}

// FetchRun is the in-memory state of one import execution.
type FetchRun struct {
	Started  time.Time
	Counters RunCounters
}

// NewFetchRun starts a new run.
func NewFetchRun() *FetchRun { return &FetchRun{Started: time.Now()} }

func (r *FetchRun) IncrRequests()   { r.Counters.TotalRequests.Add(1) }
func (r *FetchRun) IncrCreatedPE()  { r.Counters.TotalCreatedPE.Add(1) }
func (r *FetchRun) IncrUpdatedPE()  { r.Counters.TotalUpdatedPE.Add(1) }
func (r *FetchRun) IncrSkippedPE()  { r.Counters.TotalSkippedPE.Add(1) }
func (r *FetchRun) IncrCreatedTVS() { r.Counters.TotalCreatedTVS.Add(1) }
func (r *FetchRun) IncrUpdatedTVS() { r.Counters.TotalUpdatedTVS.Add(1) }
func (r *FetchRun) IncrErrors()     { r.Counters.errors.Add(1) }
func (r *FetchRun) ResetErrors()    { r.Counters.errors.Store(0) }

const errorThreshold uint64 = 20

// CheckErrors aborts the run once too many HTTP errors have occurred.
func (r *FetchRun) CheckErrors() error {
	if r.Counters.errors.Load() > errorThreshold {
		return fmt.Errorf("too much HTTP errors (>%d); please check the internet connection", errorThreshold)
	}
	return nil
}

// Fetcher carries the dependencies shared by all Sources.
type Fetcher struct {
	Config config.AppConfig
	Store  *store.Store
	HTTP   *http.Client
	Run    *FetchRun
}

// New prepares a fetcher with a client that evaluates the configured proxy on
// every request.
func New(cfg config.AppConfig, s *store.Store) (*Fetcher, error) {
	client := &http.Client{
		Transport: &http.Transport{
			DialContext:         (&net.Dialer{Timeout: 30 * time.Second}).DialContext,
			MaxIdleConns:        100,
			MaxIdleConnsPerHost: 100,
			Proxy: func(req *http.Request) (*url.URL, error) {
				return proxyFor(cfg.ProxyURL, req)
			},
		},
		Timeout: 45 * time.Second,
	}
	return &Fetcher{Config: cfg, Store: s, HTTP: client, Run: NewFetchRun()}, nil
}

func proxyFor(proxyURL string, req *http.Request) (*url.URL, error) {
	proxyURL = strings.TrimSpace(proxyURL)
	if proxyURL == "" {
		return http.ProxyFromEnvironment(req)
	}
	parsed, err := url.ParseRequestURI(proxyURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || !strings.Contains(parsed.Host, ":") {
		return http.ProxyFromEnvironment(req)
	}
	return http.ProxyURL(parsed)(req)
}

// Log appends a message to the event log, aborting the run on error.
func (f *Fetcher) Log(ctx context.Context, msg string, isError bool) error {
	return f.Store.LogEvent(ctx, msg, isError)
}

// DoGetRequest performs an HTTP GET with retries and gzip handling.
func (f *Fetcher) DoGetRequest(ctx context.Context, target string, headers map[string]string, retries uint) (*string, error) {
	var lastErr error
	for attempt := -1; attempt <= int(retries); attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		f.Run.IncrRequests()
		if err != nil {
			lastErr = err
			f.Run.IncrErrors()
			continue
		}
		req.Header.Add("Accept-Encoding", "gzip, deflate")
		req.Header.Add("Accept-Language", "de,en-US")
		req.Header.Add("User-Agent", "Mozilla/5.0 (Windows NT 6.1; rv:60.0) Gecko/20100101 Firefox/60.0")
		for key, value := range headers {
			if strings.EqualFold(key, "host") {
				req.Host = value
			} else {
				req.Header.Set(key, value)
			}
		}
		resp, err := f.HTTP.Do(req)
		if err != nil {
			lastErr = err
			f.Run.IncrErrors()
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("invalid HTTP status code %d", resp.StatusCode)
			f.Run.IncrErrors()
			if resp.StatusCode == http.StatusTooManyRequests {
				time.Sleep(60 * time.Second)
			}
			resp.Body.Close()
			continue
		}
		var reader io.ReadCloser = resp.Body
		if resp.Header.Get("Content-Encoding") == "gzip" {
			reader, err = gzip.NewReader(resp.Body)
			if err != nil {
				lastErr = err
				f.Run.IncrErrors()
				resp.Body.Close()
				continue
			}
		}
		body, err := io.ReadAll(reader)
		reader.Close()
		resp.Body.Close()
		if err != nil {
			lastErr = err
			f.Run.IncrErrors()
			continue
		}
		if text := string(body); text != "" {
			f.Run.ResetErrors()
			return &text, nil
		}
	}
	if err := f.Run.CheckErrors(); err != nil {
		return nil, err
	}
	_ = f.Log(ctx, fmt.Sprintf("Maximum retries reached for %s. Error: %v", target, lastErr), true)
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, nil
}

// GetDocument fetches and parses an HTML document.
func (f *Fetcher) GetDocument(ctx context.Context, target string) (*goquery.Document, error) {
	res, err := f.DoGetRequest(ctx, target, map[string]string{}, 3)
	if err != nil || res == nil {
		return nil, err
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(*res))
	if err != nil {
		return nil, fmt.Errorf("parse document %s: %w", target, err)
	}
	return doc, nil
}

// NewCollector builds the shared colly collector with proxy and request limits.
func (f *Fetcher) NewCollector(allowedHosts []string) (*colly.Collector, error) {
	c := colly.NewCollector(colly.AllowedDomains(allowedHosts...), colly.AllowURLRevisit())
	c.MaxDepth = 1
	c.Async = true
	c.CheckHead = false
	c.TraceHTTP = false
	c.UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:104.0) Gecko/20100101 Firefox/104.0"
	c.SetRequestTimeout(30 * time.Second)
	if proxyURL := strings.TrimSpace(f.Config.ProxyURL); proxyURL != "" {
		if err := c.SetProxy(proxyURL); err != nil {
			return nil, fmt.Errorf("configure proxy: %w", err)
		}
	}
	for _, host := range allowedHosts {
		if err := c.Limit(&colly.LimitRule{DomainGlob: host + "/**", Parallelism: 4, Delay: 25 * time.Millisecond}); err != nil {
			return nil, fmt.Errorf("configure limit for %s: %w", host, err)
		}
	}
	c.OnRequest(func(r *colly.Request) {
		f.Run.IncrRequests()
		if f.Config.Debug {
			log.Printf("Visiting '%s'\n", r.URL)
		}
	})
	c.OnResponse(func(_ *colly.Response) { f.Run.ResetErrors() })
	c.OnError(func(_ *colly.Response, _ error) {
		f.Run.IncrErrors()
		if err := f.Run.CheckErrors(); err != nil {
			log.Printf("%v\n", err)
		}
	})
	return c, nil
}

// ConnectivityCheck verifies that the upstream hosts are reachable.
func (f *Fetcher) ConnectivityCheck(ctx context.Context) error {
	for _, host := range []string{"https://www.zdf.de", "https://tvthek.orf.at", "https://www.srf.ch"} {
		response, err := f.DoGetRequest(ctx, host, map[string]string{}, 1)
		if err != nil {
			return fmt.Errorf("connectivity check failed for %s: %w", host, err)
		}
		if response == nil {
			return fmt.Errorf("connectivity check failed for %s: empty response", host)
		}
	}
	return nil
}

// IsRecentlyFetched reports whether a recent fetch makes this run unnecessary.
func (f *Fetcher) IsRecentlyFetched() bool { return f.Store.IsRecentlyFetched() }

// GetTimeOfNextUpdate returns the timestamp at which the next fetch is due.
func (f *Fetcher) GetTimeOfNextUpdate() time.Time {
	setting := f.Store.GetSetting(context.Background(), store.SettingKeyLastFetch)
	if setting == nil || setting.Value == "" {
		return time.Now()
	}
	last, err := time.Parse(time.RFC3339, setting.Value)
	if err != nil {
		return time.Now()
	}
	location, _ := time.LoadLocation(f.Config.TimeZone)
	return last.In(location).Add(time.Duration(f.Config.TimeToRefreshInMinutes) * time.Minute)
}

// WorkerPoolIdleTimeout returns the pond option for parser worker pools.
func WorkerPoolIdleTimeout() pond.Option { return pond.IdleTimeout(time.Minute) }
