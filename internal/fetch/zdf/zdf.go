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
package zdf

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/alitto/pond"

	"github.com/emschu/oerc/internal/fetch"
	"github.com/emschu/oerc/internal/model"
)

const (
	zdfHost              = "https://www.zdf.de"
	zdfAPIHost           = "https://api.zdf.de"
	zdfAPIProgramEntries = zdfAPIHost + "/cmdm/epg/broadcasts?limit=100&order=asc"
)

var (
	zdfTvShowLinkMatcher       = regexp.MustCompile(`^https?://(www\.)?zdf.de/.*`)
	zdfTvShowExternalIDMatcher = regexp.MustCompile(`[a-zA-Z0-9_-]+`)
)

// ZDFParser struct to group zdf parsing code
type ZDFParser struct {
	fetch.ParserInterface
	fetch.Parser
	zdfAPIKey     string
	pendingHashes sync.Map // per-run dedupe of program entries
}

// Base exposes the parser state shared with the fetch pipeline.
func (z *ZDFParser) Base() *fetch.Parser { return &z.Parser }

func (z *ZDFParser) PostProcess(ctx context.Context) {}

func (z *ZDFParser) PreProcess(ctx context.Context) bool {
	var err error
	decodedBytes, err := base64.StdEncoding.DecodeString("YWhCYWVNZWVrYWl5NW9oc2FpNGJlZTRraTZPb3BvaTVxdWFpbGllYg==")
	if err != nil {
		z.logError(ctx, fmt.Sprintf("Error decoding zdf api key: %v", err))
		return false
	}
	z.zdfAPIKey = string(decodedBytes)
	if z.Fetcher.Config.Debug {
		log.Printf("Using ZDF API key: %s\n", z.zdfAPIKey)
	}

	z.ParallelWorkersCount = 3
	return true
}

// method to process a single day of a single channel
func (z *ZDFParser) HandleDay(ctx context.Context, channel model.Channel, day time.Time) {
	var startDateStr = day.Format(time.RFC3339)
	var endDate = day.AddDate(0, 0, 1)
	var endDateStr = endDate.Format(time.RFC3339)

	// TODO pagination?
	apiURL := fmt.Sprintf(
		"%s&tvServices=%s&from=%s&to=%s&page=1",
		zdfAPIProgramEntries,
		url.QueryEscape(channel.TechnicalID),
		url.QueryEscape(startDateStr),
		url.QueryEscape(endDateStr),
	)
	if z.Fetcher.Config.Debug {
		log.Printf("Visit: %s\n", apiURL)
	}

	zdfProgramRequest, apiErr := z.doZDFApiBroadcastRequest(ctx, apiURL)
	if apiErr != nil {
		log.Printf("Error fetching broadcast: %v\n", apiErr)
		return
	}

	for _, broadcast := range zdfProgramRequest.BroadCasts {
		var programEntry model.ProgramEntry

		hash := model.BuildHash([]string{
			broadcast.PosID,
			broadcast.AirtimeBegin.Format(time.RFC3339),
			broadcast.PlayoutID,
			broadcast.Title,
			broadcast.TvServiceID,
		})
		z.DB.Model(model.ProgramEntry{}).
			Where("hash = ?", hash).
			Where("channel_id = ?", channel.ID).
			Preload("ImageLinks").
			Find(&programEntry)
		programEntry.Hash = hash
		if programEntry.ID != 0 && z.Fetcher.Store.IsRecentlyUpdated(&programEntry) {
			z.Fetcher.Run.IncrSkippedPE()
			continue
		}

		programEntry.TechnicalID = broadcast.PosID
		begin := broadcast.EffectiveAirtimeBegin
		end := broadcast.EffectiveAirtimeEnd

		// Use them as fallback...
		if begin.IsZero() {
			begin = broadcast.AirtimeBegin
		}
		if end.IsZero() {
			end = broadcast.AirtimeEnd
		}
		if begin.IsZero() || end.IsZero() {
			z.logError(ctx, fmt.Sprintf("Error fetching zdf program entry at POSID '%s'. Invalid airtime begin or end date.", broadcast.PosID))
			continue
		}

		// mark the hash as pending only after all validations passed, so that a
		// skipped entry cannot block the same hash for the rest of the process
		_, ok := z.pendingHashes.Load(hash)
		if ok {
			// the same hash is already getting added
			continue
		}
		z.pendingHashes.Store(hash, true)

		programEntry.StartDateTime = &begin
		programEntry.EndDateTime = &end
		programEntry.DurationMinutes = int16(programEntry.EndDateTime.Sub(*programEntry.StartDateTime).Minutes())

		programEntry.URL = fmt.Sprintf("%s%s", zdfAPIHost, broadcast.Self)
		programEntry.Title = model.TrimAndSanitizeString(broadcast.Title)

		var subTitle = model.TrimAndSanitizeString(broadcast.SubTitle)
		if len(broadcast.SubTitle) > 0 {
			// append to title
			programEntry.Title += " - " + subTitle
		}

		programEntry.Description = model.TrimAndSanitizeString(broadcast.Text)
		programEntry.Channel = channel
		programEntry.ChannelFamily = z.ChannelFamily

		// save image links
		z.handleProgramImageLinks(&programEntry, &broadcast)

		programItemAPIUrl := zdfAPIHost + broadcast.ProgrammeItem
		programEntry.Homepage = programItemAPIUrl
		apiResponse, apiErr := z.doZDFApiProgramItemRequest(ctx, programItemAPIUrl)
		if apiErr != nil {
			log.Printf("Problem fetching zdf api program item data: '%s'\n", programItemAPIUrl)
		} else {
			if len(apiResponse.Category) > 0 {
				programEntry.ConsiderTagExists(&apiResponse.Category)
			}
			if len(apiResponse.Genre) > 0 {
				programEntry.ConsiderTagExists(&apiResponse.Genre)
			}
		}

		z.saveProgramEntry(ctx, &programEntry)
		z.pendingHashes.Delete(programEntry.Hash)
	}
}

// atm only useful in zdf context
func (z *ZDFParser) handleProgramImageLinks(p *model.ProgramEntry, broadcast *zdfBroadcast) {
	if broadcast == nil || p == nil {
		// nothing to do here
		return
	}

	if len(broadcast.Images.Layouts.W2400) > 0 && !p.DoesImageLinkExist(broadcast.Images.Layouts.W2400) {
		p.ConsiderImageLinkExists(broadcast.Images.Layouts.W2400)
	}
	if len(broadcast.Images.Layouts.W1920) > 0 && !p.DoesImageLinkExist(broadcast.Images.Layouts.W1920) {
		p.ConsiderImageLinkExists(broadcast.Images.Layouts.W1920)
	}
	if len(broadcast.Images.Layouts.W1280) > 0 && !p.DoesImageLinkExist(broadcast.Images.Layouts.W1280) {
		p.ConsiderImageLinkExists(broadcast.Images.Layouts.W1280)
	}
	if len(broadcast.Images.Layouts.W768) > 0 && !p.DoesImageLinkExist(broadcast.Images.Layouts.W768) {
		p.ConsiderImageLinkExists(broadcast.Images.Layouts.W768)
	}
	if len(broadcast.Images.Layouts.W640) > 0 && !p.DoesImageLinkExist(broadcast.Images.Layouts.W640) {
		p.ConsiderImageLinkExists(broadcast.Images.Layouts.W640)
	}
	if len(broadcast.Images.Layouts.W384) > 0 && !p.DoesImageLinkExist(broadcast.Images.Layouts.W384) {
		p.ConsiderImageLinkExists(broadcast.Images.Layouts.W384)
	}
	if len(broadcast.Images.Layouts.W276) > 0 && !p.DoesImageLinkExist(broadcast.Images.Layouts.W276) {
		p.ConsiderImageLinkExists(broadcast.Images.Layouts.W276)
	}
	if len(broadcast.Images.Layouts.W240) > 0 && !p.DoesImageLinkExist(broadcast.Images.Layouts.W240) {
		p.ConsiderImageLinkExists(broadcast.Images.Layouts.W240)
	}
}

// zdfHeaders returns the standard headers required for ZDF API requests
func (z *ZDFParser) zdfHeaders() map[string]string {
	return map[string]string{
		"Host":     "api.zdf.de",
		"Accept":   "application/vnd.de.zdf.v1.0+json",
		"Origin":   zdfHost,
		"Api-Auth": "Bearer " + z.zdfAPIKey,
	}
}

func (z *ZDFParser) doZDFApiBroadcastRequest(ctx context.Context, apiURL string) (*zdfBroadcastResponse, error) {
	headers := z.zdfHeaders()
	resp, err := z.Fetcher.DoGetRequest(ctx, apiURL, headers, 3)
	if resp == nil || err != nil {
		errMsg := fmt.Sprintf("Problem fetching URL '%s' with error '%v'", apiURL, err)
		z.logError(ctx, errMsg)
		log.Println(errMsg)
		return nil, err
	}
	var response zdfBroadcastResponse
	jsonErr := json.Unmarshal([]byte(*resp), &response)
	if jsonErr != nil {
		errMsg := fmt.Sprintf("Invalid json format in zdf api response. url: '%s'", apiURL)
		z.logError(ctx, errMsg)
		log.Println(errMsg)
		return nil, jsonErr
	}
	return &response, nil
}

func (z *ZDFParser) doZDFApiProgramItemRequest(ctx context.Context, apiURL string) (*zdfProgramItemResponse, error) {
	headers := z.zdfHeaders()
	resp, err := z.Fetcher.DoGetRequest(ctx, apiURL, headers, 3)
	if resp == nil || err != nil {
		errMsg := fmt.Sprintf("Problem fetching URL '%s' with error '%v'", apiURL, err)
		z.logError(ctx, errMsg)
		log.Println(errMsg)
		return nil, err
	}
	var response zdfProgramItemResponse
	jsonErr := json.Unmarshal([]byte(*resp), &response)
	if jsonErr != nil {
		errMsg := fmt.Sprintf("Invalid json format: %s", jsonErr.Error())
		z.logError(ctx, errMsg)
		log.Println(errMsg)
		return nil, jsonErr
	}
	return &response, nil
}

// fetchTvShows method to fetch zdf tv shows
func (z *ZDFParser) FetchTVShows(ctx context.Context) {
	if !z.Fetcher.Config.EnableTVShowCollection || z.Fetcher.IsRecentlyFetched() {
		z.LogRecentFetch("Skip update of zdf tv shows")
		return
	}
	var tvShowGroups = []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n", "o", "p", "q", "r", "s", "t", "u", "v", "w", "x", "y", "z", "0+-+9"}

	// fetch all links to tv shows
	if z.Fetcher.Config.Debug {
		log.Printf("Collecting zdf tv shows ...\n")
	}
	var tvShowLinks = make([]string, 0)
	for _, group := range tvShowGroups {
		apiURL := fmt.Sprintf("%s/sendungen-a-z?group=%s", zdfHost, group)

		document, err := z.Fetcher.GetDocument(ctx, apiURL)
		if document == nil || err != nil {
			z.logError(ctx, fmt.Sprintf("Problem with http call to zdf %v", err))
			continue
		}
		document.Find(".b-content-teaser-item h3 a").Each(func(_ int, selection *goquery.Selection) {
			tvShowPage := selection.AttrOr("href", "")
			if len(tvShowPage) > 0 {
				tvShowLinks = append(tvShowLinks, zdfHost+tvShowPage)
			}
		})
	}

	// and now process them
	if z.Fetcher.Config.Debug {
		log.Printf("Processing %d zdf tv shows ...\n", len(tvShowLinks))
	}

	pool := pond.New(4, 100, fetch.WorkerPoolIdleTimeout())
	for _, singleTvShowPage := range tvShowLinks {
		singlePage := singleTvShowPage

		pool.Submit(func() {
			z.processSingleTvShow(ctx, singlePage)
		})
	}
	pool.StopAndWait()
}

func (z *ZDFParser) processSingleTvShow(ctx context.Context, singleTvShowPage string) {
	doc, err := z.Fetcher.GetDocument(ctx, singleTvShowPage)
	if doc == nil || err != nil {
		z.logError(ctx, fmt.Sprintf("Could not fetch tv show detail page at '%s'", singleTvShowPage))
		return
	}
	// var tvShowRecord model.TvShow
	plusBtn := doc.Find(".b-plus-button")

	var tvShowRecord model.TvShow
	tvShowTitle, exists := plusBtn.Attr("data-plusbar-title")
	tvShowURL, exists2 := plusBtn.Attr("data-plusbar-url")
	tvShowAPIPath, exists3 := plusBtn.Attr("data-plusbar-path")
	tvShowExternalID, exists4 := plusBtn.Attr("data-plusbar-external-id")
	tvShowID, exists5 := plusBtn.Attr("data-plusbar-id")

	if !exists || !exists2 || !exists3 || !exists4 || !exists5 {
		z.logError(ctx, fmt.Sprintf("Error finding zdf tv show information"))
		return
	}
	hash := model.BuildHash([]string{tvShowExternalID, tvShowID})
	z.DB.Where("hash = ?", hash).Find(&tvShowRecord)

	// do validation steps
	if !zdfTvShowLinkMatcher.Match([]byte(tvShowURL)) {
		z.logError(ctx, fmt.Sprintf("Unexpected zdf tv show url '%s' detected. URL was set empty.", tvShowURL))
		tvShowURL = ""
	}
	if !zdfTvShowExternalIDMatcher.Match([]byte(tvShowExternalID)) {
		z.logError(ctx, "Unexpected external id received for zdf tv show. Skipping entry.")
		return
	}
	tvShowRecord.Hash = hash
	tvShowRecord.Title = model.TrimAndSanitizeString(tvShowTitle)
	tvShowRecord.Homepage = tvShowURL
	tvShowRecord.URL = zdfHost + tvShowAPIPath
	tvShowRecord.TechnicalID = tvShowExternalID
	tvShowRecord.ChannelFamily = z.ChannelFamily

	z.saveTvShow(ctx, &tvShowRecord)
	return
}

func (z *ZDFParser) IsDateValidToFetch(day *time.Time) (bool, error) {
	if day == nil {
		return false, fmt.Errorf("invalid day")
	}

	if z.IsMoreThanXDaysInFuture(day, 43) { // = six weeks in future + today
		return false, fmt.Errorf("maximum for days in future for ZDF is 43")
	}
	location, _ := time.LoadLocation(z.Fetcher.Config.TimeZone)
	earliestDate := time.Date(2015, 2, 1, 0, 0, 0, 0, location)
	if day.Before(earliestDate) {
		return false, fmt.Errorf("maximum for days in past for ZDF is %s", earliestDate.Format(time.RFC822))
	}
	return true, nil
}

// zdfBroadcastResponse api response struct definitions
type zdfBroadcastResponse struct {
	BroadCasts []zdfBroadcast `json:"http://zdf.de/rels/cmdm/broadcasts"`
}

// zdfBroadcast zdf api object
type zdfBroadcast struct {
	PosID                 string    `json:"posId"`
	PlayoutID             string    `json:"playoutId"`
	AirtimeBegin          time.Time `json:"airtimeBegin"`
	AirtimeEnd            time.Time `json:"airtimeEnd"`
	EffectiveAirtimeBegin time.Time `json:"effectiveAirtimeBegin"`
	EffectiveAirtimeEnd   time.Time `json:"effectiveAirtimeEnd"`
	Self                  string    `json:"self"`
	Title                 string    `json:"title"`
	SubTitle              string    `json:"subtitle"`
	Text                  string    `json:"text"`
	Images                zdfImage  `json:"http://zdf.de/rels/image"`
	TvServiceID           string    `json:"tvServiceId"`
	ProgrammeItem         string    `json:"http://zdf.de/rels/cmdm/programme-item"`
}

// zdfImage zdf api object
type zdfImage struct {
	Source  string          `json:"source"`
	Layouts zdfImageLayouts `json:"layouts"`
}

// zdfImageLayouts zdf api object
type zdfImageLayouts struct {
	W2400 string `json:"2400x1350,omitempty"`
	W1920 string `json:"1920x1080,omitempty"`
	W1280 string `json:"1280x720,omitempty"`
	W1152 string `json:"1152x1296,omitempty"`
	W768  string `json:"768x432,omitempty"`
	W640  string `json:"640x720,omitempty"`
	W384  string `json:"384x216,omitempty"`
	W276  string `json:"276x155,omitempty"`
	W240  string `json:"240x270,omitempty"`
}

// zdfProgramItemResponse zdf api object
type zdfProgramItemResponse struct {
	Category string `json:"category,omitempty"`
	Genre    string `json:"genre,omitempty"`
}
