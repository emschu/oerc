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
package orf

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/gocolly/colly/v2"

	"github.com/emschu/oerc/internal/fetch"
	"github.com/emschu/oerc/internal/logging"
	"github.com/emschu/oerc/internal/model"
)

const (
	orfHost                  = "tvthek.orf.at"
	orfHostWithPrefix        = "https://" + orfHost
	orfProgramHost           = "tv.orf.at"
	orfProgramHostWithPrefix = "https://" + orfProgramHost
)

var (
	orfTvShowLinkMatcher       = regexp.MustCompile(`^https?://tvthek.orf.at/.*`)
	orfProgramEntryLinkMatcher = regexp.MustCompile(`^https?://(tv|okidoki).orf.at/.*`)
	orfDailyProgramURLMatcher  = regexp.MustCompile(`^/program/[a-zA-Z0-9]+/index.*\.html$`)
)

// ORFParser struct to group orf parsing code
type ORFParser struct {
	fetch.ParserInterface
	fetch.Parser
}

// Base exposes the parser state shared with the fetch pipeline.
func (o *ORFParser) Base() *fetch.Parser { return &o.Parser }

func (o *ORFParser) PostProcess(ctx context.Context) {}

func (o *ORFParser) PreProcess(ctx context.Context) bool {
	o.ParallelWorkersCount = 4
	return true
}

// fetchTvShow: This method checks all the tv shows
func (o *ORFParser) FetchTVShows(ctx context.Context) {
	if !o.Fetcher.Config.EnableTVShowCollection || o.Fetcher.IsRecentlyFetched() {
		o.LogRecentFetch(ctx, "Skip update of ORF TV shows")
		return
	}

	c, err := o.newOrfCollector()
	if err != nil {
		o.logError(ctx, fmt.Sprintf("Problem creating ORF collector: %v", err))
		return
	}

	c.OnHTML(".b-teaser", func(element *colly.HTMLElement) {
		var title, url string
		a := element.DOM.Find("a")
		titleInput, ex := a.Attr("title")
		if ex {
			title = model.TrimAndSanitizeString(titleInput)
		}
		urlInput, ex2 := a.Attr("href")
		if ex2 {
			if !orfTvShowLinkMatcher.Match([]byte(urlInput)) {
				o.logError(ctx, fmt.Sprintf("Unexpected orf tv show url detected for title '%s'. Was set to empty.", title))
				urlInput = ""
			}
			url = urlInput
		}
		if title == "" {
			o.logError(ctx, fmt.Sprint("Empty title for orf tv show detected"))
			return
		}
		var hash = model.BuildHash([]string{
			fmt.Sprintf("%d", int(o.ChannelFamily.ID)),
			title,
			"tv-show",
		})
		var tvShow = &model.TvShow{
			ManagedRecord: model.ManagedRecord{
				Title:           title,
				URL:             url,
				Hash:            hash,
				Homepage:        url,
				ChannelFamily:   o.ChannelFamily,
				ChannelFamilyID: o.ChannelFamily.ID, // 4 = orf
			},
		}

		show := model.TvShow{}
		o.DB.Where("hash = ?", hash).Find(&show)
		if show.ID != 0 {
			tvShow.ID = show.ID
		}
		o.saveTvShow(ctx, tvShow)
	})

	err = c.Visit(orfHostWithPrefix + "/profiles")
	if err != nil {
		o.logError(ctx, fmt.Sprintf("ORF parser fetch url error: %v", err))
	}
	c.Wait()
}

// HandleDay method to fetch a single day of ORF
func (o *ORFParser) HandleDay(ctx context.Context, channel model.Channel, day time.Time) {
	queryURL := fmt.Sprintf("https://tv.orf.at/program/%s", channel.TechnicalID)

	c, err := o.newOrfCollector()
	if err != nil {
		o.logError(ctx, fmt.Sprintf("Problem creating ORF collector: %v", err))
		return
	}
	dateDayDiff := o.getDaysBetween(day, time.Now())

	var programDetailURLPerDay string
	c.OnHTML("li.lane-item", func(dayElement *colly.HTMLElement) {
		if programDetailURLPerDay != "" {
			return
		}
		attr := dayElement.Attr("data-ds-day-index")
		dayIdx, err := strconv.ParseInt(attr, 10, 64)
		if err != nil {
			return
		}
		if int(dayIdx) == dateDayDiff {
			dayElement.ForEach("a", func(_ int, linkElement *colly.HTMLElement) {
				s := linkElement.Attr("href")
				if orfDailyProgramURLMatcher.MatchString(s) {
					programDetailURLPerDay = s
				} else {
					o.logError(ctx, fmt.Sprintf("Unexpected orf program url '%s'", model.TrimAndSanitizeString(s)))
					return
				}
			})
		}
	})
	err = c.Visit(queryURL)
	if err != nil {
		o.logError(ctx, fmt.Sprintf("Problem fetching orf url '%s'. Error: %v.", queryURL, err))
		return
	}
	c.Wait()

	if len(programDetailURLPerDay) == 0 {
		o.logError(ctx, "No daily program orf url found")
		return
	}

	location, _ := time.LoadLocation(o.Fetcher.Config.TimeZone)

	c.OnHTML("li.broadcast", func(element *colly.HTMLElement) {
		title := model.TrimAndSanitizeString(element.DOM.Find("div.series-title").Text())
		subTitle := model.TrimAndSanitizeString(element.DOM.Find("div.episode-title").Text())
		detailLink := element.DOM.Find("div.series-title a")
		startTimeStr := model.TrimAndSanitizeString(element.Attr("data-start-time"))
		endTimeStr := model.TrimAndSanitizeString(element.Attr("data-end-time"))
		description := model.TrimAndSanitizeStringWithNewLines(element.DOM.Find("div.meta-data").Text())

		if len(subTitle) > 0 {
			title += " - " + subTitle
		}
		if title == "" {
			logging.From(ctx).Warn(ctx, "Skipping ORF program item with empty title")
			return
		}
		if startTimeStr == "" || endTimeStr == "" {
			logging.From(ctx).Warn(ctx, fmt.Sprintf("Skipping ORF program item %q with missing start or end time", title))
			return
		}

		var url string
		url, _ = detailLink.Attr("href")
		if strings.TrimSpace(url) == "" {
			// without a link there is no valid program entry url to process
			return
		}
		resolvedURL, urlErr := resolveOrfURL(url)
		if urlErr != nil {
			o.logError(ctx, fmt.Sprintf("Unexpected/Invalid orf program url '%s'. Skipping entry.", model.TrimAndSanitizeString(url)))
			return
		}
		url = resolvedURL

		if len(url) > 0 && !orfProgramEntryLinkMatcher.MatchString(url) {
			o.logError(ctx, fmt.Sprintf("Unexpected/Invalid orf program entry on page '%s'. Skipping entry with url '%s'.",
				model.TrimAndSanitizeString(programDetailURLPerDay), model.TrimAndSanitizeString(url)))
			return
		}

		var programEntry model.ProgramEntry
		programEntry.URL = model.TrimAndSanitizeString(url)

		// handle start date time
		startDateTime, fail := model.ParseDate(startTimeStr, location)
		if fail {
			return
		}

		// handle end date time
		endDateTime, fail := model.ParseDate(endTimeStr, location)
		if fail {
			return
		}

		programEntry.StartDateTime = &startDateTime
		programEntry.EndDateTime = &endDateTime
		programEntry.DurationMinutes = int16(programEntry.EndDateTime.Sub(*programEntry.StartDateTime).Minutes())

		hash := model.BuildHash([]string{
			startDateTime.String(),
			endDateTime.String(),
			title,
			url,
			strconv.Itoa(int(channel.ID)),
			strconv.Itoa(int(o.ChannelFamily.ID)),
			"program-entry",
		})
		programEntry.Hash = hash
		programEntry.TechnicalID = hash

		entry := model.ProgramEntry{}
		o.DB.Model(&entry).Where("hash = ?", programEntry.Hash).Where("channel_id = ?", channel.ID).Preload("ImageLinks").Find(&entry)
		if entry.ID != 0 {
			if o.Fetcher.Store.IsRecentlyUpdated(&entry) {
				o.Fetcher.Run.IncrSkippedPE()
				return
			}
			programEntry = entry
		}

		programEntry.Title = title
		if len(description) > 0 {
			programEntry.Description = description + "<br/>"
		}
		programEntry.ChannelFamily = o.ChannelFamily
		programEntry.ChannelFamilyID = o.ChannelFamily.ID
		programEntry.Channel = channel
		programEntry.ChannelID = channel.ID

		if url != "" && !strings.Contains(url, "okidoki.orf.at") {
			requestHeaders := map[string]string{"Origin": "tv.orf.at", "Host": "tv.orf.at", "Accept": "text/html"}
			response, err := o.Fetcher.DoGetRequest(ctx, url, requestHeaders, 3)
			if err != nil || response == nil {
				o.logError(ctx, fmt.Sprintf("Problem fetching orf URL '%s'", url))
				return
			}
			// Load the HTML document
			reader := strings.NewReader(*response)
			doc, err := goquery.NewDocumentFromReader(reader)
			if err != nil {
				o.logError(ctx, fmt.Sprintf("error fetching orf program entry: %v", err))
				return
			}
			desc := model.TrimAndSanitizeString(doc.Find("div.document-content p.broadcast-programtext").Text())
			if len(desc) > 0 {
				programEntry.Description += desc
			}
			programEntry.Homepage = url

			doc.Find("div.broadcast-data a.broadcast-category").Each(func(_ int, selection *goquery.Selection) {
				genre := model.TrimAndSanitizeString(selection.Text())
				if len(genre) > 0 && len(genre) < 48 {
					programEntry.ConsiderTagExists(&genre)
				}
			})
		}

		// handle item images
		imageLinks := make([]model.ImageLink, 0)
		element.ForEach("figure.broadcast-image img", func(_ int, imageElement *colly.HTMLElement) {
			imgLink := imageElement.Attr("src")
			if strings.TrimSpace(imgLink) == "" {
				// empty image sources must not become the host root url
				return
			}
			resolvedImgLink, imgErr := resolveOrfURL(imgLink)
			if imgErr != nil {
				o.logError(ctx, fmt.Sprintf("Unexpected/Invalid orf image url '%s'. Skipping image.", model.TrimAndSanitizeString(imgLink)))
				return
			}
			imgLink = resolvedImgLink

			for _, existingImgLinkEntry := range programEntry.ImageLinks {
				if existingImgLinkEntry.URL == imgLink {
					// already existing
					return
				}
			}
			imageLinks = append(imageLinks, model.ImageLink{URL: imgLink})
		})
		programEntry.ImageLinks = append(programEntry.ImageLinks, imageLinks...)

		o.saveProgramEntry(ctx, &programEntry)
	})

	err = c.Visit(fmt.Sprintf("%s%s", orfProgramHostWithPrefix, programDetailURLPerDay))
	if err != nil {
		o.logError(ctx, fmt.Sprintf("Error of orf collector in url '%s': %v", queryURL, err))
	}
	c.Wait()
}

func (o *ORFParser) getDaysBetween(day time.Time, now time.Time) int {
	location, _ := time.LoadLocation(o.Fetcher.Config.TimeZone)
	// compare the calendar days in the configured time zone, not in the
	// potentially different system time zone of the parameters
	dayLocal := day.In(location)
	nowLocal := now.In(location)
	// noon in UTC avoids daylight saving boundaries in the day difference
	first := time.Date(dayLocal.Year(), dayLocal.Month(), dayLocal.Day(), 12, 0, 0, 0, time.UTC)
	second := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 12, 0, 0, 0, time.UTC)
	return int(first.Sub(second).Hours() / 24)
}

// resolveOrfURL resolves a relative or protocol-relative url against the orf
// program host, so that no doubled host prefixes are generated
func resolveOrfURL(href string) (string, error) {
	trimmed := strings.TrimSpace(href)
	if trimmed == "" {
		return "", fmt.Errorf("empty orf url")
	}
	base, err := url.Parse(orfProgramHostWithPrefix + "/")
	if err != nil {
		return "", err
	}
	resolved, err := base.Parse(trimmed)
	if err != nil {
		return "", err
	}
	if resolved.Host == "" {
		return "", fmt.Errorf("invalid orf url '%s'", href)
	}
	return resolved.String(), nil
}

func (o *ORFParser) IsDateValidToFetch(day *time.Time) (bool, error) {
	if day == nil {
		return false, fmt.Errorf("invalid day")
	}

	if o.IsMoreThanXDaysInFuture(day, 22) {
		return false, fmt.Errorf("maximum for days in future for ORF is 22")
	}

	if o.IsMoreThanXDaysInPast(day, 15) {
		return false, fmt.Errorf("maximum for days in past for ORF is 15")
	}
	return true, nil
}

// helper method to get a collector instance
func (o *ORFParser) newOrfCollector() (*colly.Collector, error) {
	collector, err := o.Fetcher.NewCollector([]string{orfHost, orfProgramHost, "on.orf.at"})
	if err != nil {
		return nil, err
	}
	collector.Async = false
	return collector, nil
}
