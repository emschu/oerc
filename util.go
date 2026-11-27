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
package main

import (
	"compress/gzip"
	"crypto/md5"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/alitto/pond"
	"github.com/glebarez/sqlite"
	"github.com/gocolly/colly/v2"
	"github.com/microcosm-cc/bluemonday"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

var (
	newLineMatcher  = *regexp.MustCompile(`\r?\n+`)
	tabMatcher      = *regexp.MustCompile(`\t+`)
	wsMatcher       = *regexp.MustCompile(`\s+`)
	sanitizerPolicy = bluemonday.UGCPolicy()
	httpClient      = &http.Client{
		Transport: &http.Transport{
			DialContext: (&net.Dialer{
				Timeout: 30 * time.Second,
			}).DialContext,
			MaxIdleConns:        100,
			MaxIdleConnsPerHost: 100,
			// evaluate the configured proxy on each request instead of on package
			// initialization, because the configuration is loaded afterwards
			Proxy: func(req *http.Request) (*url.URL, error) {
				return getHTTPProxy()(req)
			},
		},
		Timeout: time.Second * 45,
	}
)

const (
	settingKeyLastFetch             = "last_fetch_time"
	settingKeyLastSearch            = "last_search_time"
	settingKeyRequestsTotal         = "general_request_counter"
	settingKeyRequestsLastExecution = "last_request_counter"
)

var dBReference *gorm.DB

// connection closing logic should be handled by another part of the application, it's not implicit
func getDb() *gorm.DB {
	if dBReference == nil {
		conf := GetAppConf()

		gormLogger := logger.New(
			log.New(os.Stdout, "\r\n", log.LstdFlags),
			logger.Config{
				SlowThreshold: 3 * time.Second,
				LogLevel:      logger.Silent,
				Colorful:      true,
			},
		)

		if strings.ToLower(conf.DbType) == "postgres" {
			var sslModeStr string
			if !conf.DbSSLEnabled {
				sslModeStr = "disable"
			} else {
				sslModeStr = "require"
			}
			connectionString := fmt.Sprintf("host=%s port=%d user=%s dbname=%s password=%s sslmode=%s TimeZone=%s",
				conf.DbHost, conf.DbPort, conf.DbUser, conf.DbName, conf.DbPassword, sslModeStr, appConf.TimeZone)
			db, err := gorm.Open(postgres.Open(connectionString), &gorm.Config{
				SkipDefaultTransaction: true,
				DisableAutomaticPing:   false,
				Logger:                 gormLogger,
				PrepareStmt:            true,
				FullSaveAssociations:   true,
				NamingStrategy: schema.NamingStrategy{
					TablePrefix:   fmt.Sprintf("%s.", conf.DbSchema),
					SingularTable: false,
				},
			})
			if err != nil {
				log.Printf("Error connecting to the database. Is it running and configured correctly?\n")
				log.Fatal(err)
				return nil
			}
			s, err := db.DB()
			if err != nil {
				log.Printf("Error connecting to the database. Is it running and configured correctly?\n")
				log.Fatal(err)
				return nil
			}
			s.SetMaxOpenConns(50)

			dBReference = db
		} else if strings.ToLower(conf.DbType) == "sqlite" {
			db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&cache=shared", resolvePath(conf.DbHost))), &gorm.Config{
				SkipDefaultTransaction: true,
				DisableAutomaticPing:   false,
				Logger:                 gormLogger,
				PrepareStmt:            true,
				FullSaveAssociations:   true,
				NamingStrategy: schema.NamingStrategy{
					SingularTable: false,
				},
			})
			if err != nil {
				log.Printf("Error connecting to the sqlite database. Is it running and configured correctly?\n")
				log.Fatal(err)
				return nil
			}
			s, err := db.DB()
			if err != nil {
				log.Printf("Error connecting to the sqlite database. Is it running and configured correctly?\n")
				log.Fatal(err)
				return nil
			}
			s.SetMaxOpenConns(1)
			s.SetMaxIdleConns(1)

			dBReference = db
		} else {
			log.Fatalf("DbType '%s' is not implemented.", appConf.DbType)
		}
	}
	return dBReference
}

// resolvePath: helper method to resolve unix paths like "~"
func resolvePath(path string) string {
	if strings.HasPrefix(path, "~") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, path[1:])
		}
	}
	return path
}

// getHTTPProxy: method to get the http proxy of the app or nil of none configured
func getHTTPProxy() func(r *http.Request) (*url.URL, error) {
	// do proxy configuration
	proxyURLStr := GetAppConf().ProxyURL
	if len(strings.TrimSpace(proxyURLStr)) > 0 {
		proxyURL, err := url.ParseRequestURI(proxyURLStr)
		if err != nil {
			log.Printf("Error in proxy configuration url: %v\n", err)
			return http.ProxyFromEnvironment
		}
		if proxyURL.Scheme == "" || proxyURL.Host == "" || !strings.Contains(proxyURL.Host, ":") {
			log.Printf("Warning: Invalid proxy scheme/host or missing port detected!\n")
			return http.ProxyFromEnvironment
		}
		return http.ProxyURL(proxyURL)
	}
	return http.ProxyFromEnvironment
}

// central method to do http get requests in this application, retry count relates to (idle) connection count!
//
//goland:noinspection GoDeferInLoop
func doGetRequest(target string, requestHeaders map[string]string, retries uint) (*string, error) {
	// global http client
	var lastErr error
	for attempt := -1; attempt <= int(retries); attempt++ {
		req, err := http.NewRequest("GET", target, nil)
		// increment global request counter

		atomic.AddUint64(&status.TotalRequests, 1)

		if err != nil {
			lastErr = err
			incrErr()
			continue
		}
		// default headers
		req.Header.Add("Accept-Encoding", "gzip, deflate")
		req.Header.Add("Accept-Language", "de,en-US")
		req.Header.Add("User-Agent", "Mozilla/5.0 (Windows NT 6.1; rv:60.0) Gecko/20100101 Firefox/60.0")

		// apply given headers
		if requestHeaders != nil {
			for key, value := range requestHeaders {
				if strings.ToLower(key) == "host" {
					req.Host = value
				} else {
					req.Header.Set(key, value)
				}
			}
		}

		resp, err := httpClient.Do(req)
		if err != nil {
			lastErr = err
			incrErr()
			continue
		}
		if resp == nil {
			incrErr()
			continue
		}
		// close resp
		defer func() {
			err := resp.Body.Close()
			if err != nil {
				log.Printf("Error during closing http body: %v.\n", err)
			}
		}()

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			log.Printf("Unexpected HTTP status code '%d' for url '%s'.\n", resp.StatusCode, target)
			lastErr = fmt.Errorf("invalid HTTP status code '%d'", resp.StatusCode)
			if resp.StatusCode == 429 {
				// 429 == "Too many requests", so wait a little
				time.Sleep(60 * time.Second)
			}
			incrErr()
			continue
		}

		if attempt >= int(retries) {
			// leave
			incrErr()
			continue
		}
		// handle encoding-specific stuff
		var reader io.ReadCloser
		switch resp.Header.Get("Content-Encoding") {
		//goland:noinspection GoDeferInLoop
		case "gzip":
			if resp.Body != nil {
				reader, err = gzip.NewReader(resp.Body)
				defer func() {
					if reader == nil {
						return
					}
					err := reader.Close()
					if err != nil {
						appLog(fmt.Sprintf("Problem during close of gzip stream: %v", err))
						incrErr()
					}
				}()
				if err != nil {
					log.Printf("problem reading gzip input. error: %v\n", err)
					lastErr = err
					incrErr()
					continue
				}
			}
		default:
			// no compression
			reader = resp.Body
		}
		body, _ := io.ReadAll(reader)
		text := string(body)
		if len(text) > 0 {
			resetErr()
			return &text, nil
		}
	}
	appLog(fmt.Sprintf("Maximum number of retries reached for http request for url '%s'. Error: %v", target, lastErr))
	// fallback
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, nil
}

// generateDateRangeInPastAndFuture date range generator for today +- given days
func generateDateRangeInPastAndFuture(daysInPast, daysInFuture uint) *[]time.Time {
	var dates []time.Time
	year, month, day := time.Now().Date()
	today, _ := time.Parse("2006-01-02T15:04:05", fmt.Sprintf("%04d-%02d-%02dT00:00:00", year, int8(month), day))

	// set time zone
	location, _ := time.LoadLocation(GetAppConf().TimeZone)
	today = today.In(location)

	dates = append(dates, today)
	for i := 1; i <= int(daysInFuture); i++ {
		dates = append(dates, today.AddDate(0, 0, i))
	}
	for i := 1; i <= int(daysInPast); i++ {
		dates = append(dates, today.AddDate(0, 0, -i))
	}
	// sort slice by date, from past to future
	sort.Slice(dates, func(i, j int) bool {
		return dates[i].Before(dates[j])
	})
	return &dates
}

// generateDateRangeBetweenDates: get a slice of dates between a and b (inclusive),
// both bounds are normalized to midnight and calendar days are used instead of
// 24 hour blocks, so that daylight saving changes are handled correctly
func generateDateRangeBetweenDates(startDate time.Time, endDate time.Time) *[]time.Time {
	firstDate := startDate
	lastDate := endDate
	if endDate.Before(startDate) {
		// tolerate reversed ranges
		firstDate = endDate
		lastDate = startDate
	}
	firstMidnight := time.Date(firstDate.Year(), firstDate.Month(), firstDate.Day(), 0, 0, 0, 0, firstDate.Location())
	lastMidnight := time.Date(lastDate.Year(), lastDate.Month(), lastDate.Day(), 0, 0, 0, 0, lastDate.Location())

	dates := []time.Time{firstMidnight}
	for current := firstMidnight.AddDate(0, 0, 1); !current.After(lastMidnight); current = current.AddDate(0, 0, 1) {
		dates = append(dates, current)
	}
	return &dates
}

// trimAndSanitizeString this function should be used for all user input (strings)
func trimAndSanitizeString(rawString string) string {
	res := newLineMatcher.ReplaceAllString(rawString, "")
	res = tabMatcher.ReplaceAllString(res, "")
	res = wsMatcher.ReplaceAllString(res, " ")
	res = sanitizeContent(&res)
	return strings.TrimSpace(res)
}

// appLog this function should be used to write log entries to the db log
func appLog(msg string) {
	infoLog(msg)

	log.Printf("error in parse process: '%s'\n", msg)
}

// appLog this function should be used to write log entries to the db log
func infoLog(msg string) {
	db := getDb()
	parsingError := &LogEntry{}
	parsingError.Message = trimAndSanitizeString(msg)
	db.Save(parsingError)

	if verboseGlobal {
		log.Printf("info log: '%s'\n", msg)
	}
}

// saveProgramEntryRecord: method to store or create a program entry gorm record
func (p *ProgramEntry) saveProgramEntryRecord(db *gorm.DB) {
	if p.ID != 0 {
		// limit description field
		if len(p.Description) > 30000 {
			if isDebug() {
				panic(fmt.Errorf("program entry description too long %s", p.URL))
			}
			p.Description = p.Description[0:30000]
		}

		if verboseGlobal {
			log.Printf("Updating program entry #%d.\n", p.ID)
		}
		if err := db.Model(&p).Updates(map[string]any{
			"Description":     p.Description,
			"StartDateTime":   p.StartDateTime,
			"EndDateTime":     p.EndDateTime,
			"DurationMinutes": p.DurationMinutes,
			"Tags":            p.Tags,
			"Title":           p.Title,
			"Homepage":        p.Homepage,
			"LastCheck":       time.Now(),
		}).Error; err != nil {
			log.Printf("error updating program entry #%d: %v\n", p.ID, err)
		}
		// persist image links explicitly, a plain Updates() call does not save associations
		if len(p.ImageLinks) > 0 {
			// delete and recreate the links, gorm's association Replace would only
			// null the foreign keys of removed links instead of deleting the rows
			if err := db.Where("program_entry_id = ?", p.ID).Delete(&ImageLink{}).Error; err != nil {
				log.Printf("error deleting image links of program entry #%d: %v\n", p.ID, err)
			}
			for i := range p.ImageLinks {
				p.ImageLinks[i].ID = 0
				p.ImageLinks[i].ProgramEntryID = p.ID
			}
			if err := db.Create(&p.ImageLinks).Error; err != nil {
				log.Printf("error saving image links of program entry #%d: %v\n", p.ID, err)
			}
		}

		atomic.AddUint64(&status.TotalUpdatedPE, 1)
	} else {
		now := time.Now()
		p.LastCheck = &now

		if verboseGlobal {
			log.Printf("Create new program entry '%s' starting at '%s'.\n",
				p.Title,
				p.StartDateTime.Format(time.RFC3339))
		}
		db.Create(&p)

		atomic.AddUint64(&status.TotalCreatedPE, 1)

		if db.Error != nil {
			log.Println(db.Error)
		}
	}
}

// getDocument: method to get a goquery object of a URL
func getDocument(apiURL string) (*goquery.Document, error) {
	res, err := doGetRequest(apiURL, map[string]string{}, 3)
	if res == nil || err != nil {
		return nil, err
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(*res))
	if err != nil {
		return nil, fmt.Errorf("problem fetching document URL '%s'. %v", apiURL, err)
	}
	return doc, nil
}

// saveTvShowRecord: general function to save a tv show record
func (t *TvShow) saveTvShowRecord(db *gorm.DB) {
	if t.ID == 0 {
		// create new tv show
		db.Create(&t)

		atomic.AddUint64(&status.TotalCreatedTVS, 1)

		if verboseGlobal {
			log.Printf("create tv show #%d \n", t.ID)
		}
	} else {
		// tv show exists: update
		db.Model(&t).Updates(TvShow{
			ManagedRecord: ManagedRecord{
				Title:    t.Title,
				URL:      t.URL,
				Homepage: t.Homepage,
			},
		})

		atomic.AddUint64(&status.TotalUpdatedTVS, 1)

		if verboseGlobal {
			log.Printf("update tv show #%d \n", t.ID)
		}
	}
}

// isRecentlyUpdated: method to check if program entry record was updated recently
func (p *ProgramEntry) isRecentlyUpdated() bool {
	if p.LastCheck == nil || p.LastCheck.IsZero() || GetAppConf().ForceUpdate {
		return false
	}
	secDiff := time.Since(*p.LastCheck).Seconds()
	if secDiff < float64(GetAppConf().TimeToRefreshInMinutes*60) {
		return true
	}
	return false
}

// isRecentlyFetched method to check if there was a recent fetch job
func isRecentlyFetched() bool {
	if GetAppConf().ForceUpdate {
		return false
	}
	set := getSetting(settingKeyLastFetch)
	if set != nil && set.ID != 0 && len(set.Value) > 0 {
		lastUpdateTime, err := time.Parse(time.RFC3339, set.Value)
		if err != nil {
			log.Printf("Could not parse '%s' as date", set.Value)
			return false
		}

		location, _ := time.LoadLocation(GetAppConf().TimeZone)
		lastUpdateTime = lastUpdateTime.In(location)
		minDiff := time.Since(lastUpdateTime).Minutes()
		if minDiff < float64(GetAppConf().TimeToRefreshInMinutes) {
			return true
		}
	}
	return false
}

// buildHash: Method to build a hash of the given string parts
func buildHash(in []string) string {
	var val = strings.Join(in, ":")
	return fmt.Sprintf("%x", md5.Sum([]byte(val)))
}

// this definition is important for default values
var settings = map[string]string{
	settingKeyLastFetch:             "",
	settingKeyRequestsTotal:         "0",
	settingKeyRequestsLastExecution: "0",
}

func getSetting(key string) *Settings {
	return getOrCreateSetting(key)
}

func getOrCreateSetting(key string) *Settings {
	db := getDb()

	var setting Settings
	db.Model(&Settings{}).Where("setting_key = ?", key).Find(&setting)
	if setting.ID == 0 {
		// get default defaultValue of definition above
		defaultValue := settings[key]
		db.Model(&Settings{}).Create(&Settings{SettingKey: key, Value: defaultValue})
		db.Model(&Settings{}).Where("setting_key = ?", key).Find(&setting)
	}
	// FIXME!
	if setting.ID == 0 {
		return nil
	}
	return &setting
}

func setSetting(key string, val string) {
	setting := getOrCreateSetting(key)
	db := getDb()
	db.Model(&setting).Update("value", val)
}

// method to sanitize a string
func sanitizeContent(content *string) string {
	return sanitizerPolicy.Sanitize(*content)
}

// error handling vars
var (
	appInError         = false
	globalErrorCounter uint64
)

const (
	errorThreshold uint64 = 20
)

// incrErr: global error counter increment
func incrErr() {
	atomic.AddUint64(&globalErrorCounter, 1)
}

// checkErr: global error check method, if counter is too high, exit application with error exit code 1
func checkErr() {
	errorCount := atomic.LoadUint64(&globalErrorCounter)
	if !appInError && errorCount > errorThreshold {
		appInError = true
	}
	if appInError {
		appLog(fmt.Sprintf("Too much HTTP errors (>%d). Cancel program. Please connect to the internet.", errorThreshold))
		os.Exit(1)
	}
}

// resetErr: global error counter reset method
func resetErr() {
	errorCount := atomic.LoadUint64(&globalErrorCounter)
	if errorCount != 0 {
		atomic.StoreUint64(&globalErrorCounter, 0)
	}
}

// general connectivity check, should be called on startup of the fetch process
func connectivityCheck() (bool, error) {
	hostsToCheck := &[]string{
		zdfHost,
		orfHostWithPrefix,
		srfHostWithPrefix,
	}
	for _, v := range *hostsToCheck {
		response, err := doGetRequest(v, map[string]string{}, 1)
		if err != nil {
			log.Println("Are you connected to the internet?")
			return false, fmt.Errorf("general network internet connectivity check failed. Message: %v", err)
		}
		if response == nil {
			log.Println("Are you connected to the internet?")
			return false, fmt.Errorf("general network internet connectivity check failed")
		}
	}
	return true, nil
}

// method to get general colly collector instance used by all parsers. Allowed hostnames have to be defined to work.
func baseCollector(allowedHosts []string) *colly.Collector {
	c := colly.NewCollector(colly.AllowedDomains(allowedHosts...), colly.AllowURLRevisit())
	c.MaxDepth = 1
	c.Async = true
	c.CheckHead = false
	c.TraceHTTP = false
	c.UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:104.0) Gecko/20100101 Firefox/104.0"
	c.SetRequestTimeout(30 * time.Second)

	// configure proxy
	proxyURL := GetAppConf().ProxyURL
	if len(proxyURL) > 0 {
		proxyErr := c.SetProxy(proxyURL)
		if proxyErr != nil {
			panic(proxyErr)
		}
	}

	for _, singleHost := range allowedHosts {
		limitErr := c.Limit(&colly.LimitRule{
			DomainGlob:  singleHost + "/**",
			Parallelism: 4,
			Delay:       25 * time.Millisecond,
		})
		if limitErr != nil {
			log.Fatalf("%s\n", limitErr)
		}
	}
	c.OnRequest(func(r *colly.Request) {
		if verboseGlobal {
			log.Printf("Visiting '%s'\n", r.URL)
		}
		atomic.AddUint64(&status.TotalRequests, 1)
	})
	c.OnResponse(func(_ *colly.Response) {
		resetErr()
	})
	c.OnError(func(_ *colly.Response, _ error) {
		incrErr()
		checkErr()
	})
	return c
}

// ClearLogs method to clear the application's logs
func ClearLogs() {
	db := getDb()

	db.Where("id > 0").Delete(&LogEntry{})
}

// ClearAll method to clear (almost) all the db data - except channels + channels channelFamilyKeys
func ClearAll() {
	ClearLogs()
	ClearRecommendations()

	db := getDb()
	db.Where("id > 0").Delete(&TvShow{})
	db.Where("id > 0").Delete(&ImageLink{})

	db.Exec("DELETE FROM collision_entries;")
	db.Where("id > 0").Delete(&ProgramEntry{})
	db.Where("id > 0").Delete(&Settings{})
}

// ClearRecommendations method to clear ALL the recommendations from the database
func ClearRecommendations() {
	db := getDb()

	db.Where("id > 0").Delete(&Recommendation{})
}

// ClearOldRecommendations method to clear all the OLD(=past) recommendations
func ClearOldRecommendations() {
	db := getDb()

	db.Where("start_date_time < ?", time.Now()).Delete(&Recommendation{})
}

// ClearDeprecations method to clear deprecation status of all program entries (= reset overlap status)
func ClearDeprecations() {
	db := getDb()

	result := db.Model(&ProgramEntry{}).Where("is_deprecated = true").
		Updates(map[string]any{"is_deprecated": false, "last_collision_check": nil})
	if result.Error != nil {
		log.Printf("error clearing deprecation status of program entries: %v\n", result.Error)
	}
}

func getWorkerPoolIdleTimeout() pond.Option {
	return pond.IdleTimeout(1 * time.Minute)
}

// get chunks out of a single string slice
func chunkStringSlice(slice []string, size int) [][]string {
	var chunks [][]string
	if size == 0 {
		log.Printf("Warning: Invalid zero size for slice chunking")
		return chunks
	}
	if len(slice) == 0 {
		return chunks
	}
	for {
		if len(slice) == 0 {
			break
		}
		if len(slice) < size {
			size = len(slice)
		}
		chunks = append(chunks, append(make([]string, 0), slice[0:size]...))
		slice = slice[size:]
	}
	return chunks
}

// dateTimeLayouts contains all date time layouts parseDate() accepts: RFC3339
// for example for ORF page attributes, and database specific formats as returned
// by the status view, like "2026-08-26 21:00:00+02:00" (sqlite) or
// "2026-08-26 21:00:00+02" (postgres).
var dateTimeLayouts = []string{
	time.RFC3339,
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999-07",
	"2006-01-02 15:04:05",
}

func parseDate(datetimeStr string, location *time.Location) (time.Time, bool) {
	var dateTime time.Time
	var parsed = false
	for _, layout := range dateTimeLayouts {
		var candidate time.Time
		var err error
		if layout == time.RFC3339 {
			candidate, err = time.Parse(layout, datetimeStr)
		} else {
			// date times without time zone information are interpreted in the given location
			candidate, err = time.ParseInLocation(layout, datetimeStr, location)
		}
		if err == nil && !candidate.IsZero() {
			dateTime = candidate
			parsed = true
			break
		}
	}
	if !parsed {
		appLog(fmt.Sprintf("Problem with parsing date time '%s'.", datetimeStr))
		return time.Time{}, true
	}
	dateTime = dateTime.In(location)
	return dateTime, false
}

// getProgramOf to work with program entries, without deprecated entries
func getProgramOf(start *time.Time, end *time.Time, channel *Channel) (*[]ProgramEntry, error) {
	db := getDb()
	var entries []ProgramEntry
	// 14 day = max range
	var endDateTime = *end
	if end.Sub(*start).Hours()/24 > 14 {
		endDateTime = time.Now().Add(14 * 24 * time.Hour)
	}
	entryQuery := db.Model(&ProgramEntry{}).Where("start_date_time between ? and ?", start, endDateTime).
		Preload("Channel").
		Preload("Channel.ChannelFamily").
		Preload("ImageLinks").
		Preload("CollisionEntries").
		Order("channel_id")
	if channel != nil {
		entryQuery.Where("channel_id", channel.ID)
	}
	entryQuery.Where("is_deprecated is false")

	result := entryQuery.Find(&entries)
	if result.Error != nil {
		return nil, fmt.Errorf("error fetching program items: %w", result.Error)
	}
	return &entries, nil
}

// getAllProgramEntriesOf to work with program entries, without deprecated entries
func getAllProgramEntriesOf(start, end time.Time) (*[]ProgramEntry, error) {
	allEntries := make([]ProgramEntry, 0)

	channels, err := getChannels()
	if err != nil {
		return nil, err
	}
	for _, channel := range *channels {
		channelPtr := channel
		programResponse, err := getProgramOf(&start, &end, &channelPtr)
		if err != nil {
			return nil, err
		}
		if programResponse == nil {
			continue
		}

		programEntries := *programResponse
		for i := range programEntries {
			allEntries = append(allEntries, programEntries[i])
		}
	}

	return &allEntries, nil
}
