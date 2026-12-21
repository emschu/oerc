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

// Package server serves the JSON API and the embedded browser client.
package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"

	"github.com/emschu/oerc/internal/app"
	"github.com/emschu/oerc/internal/assets"
	"github.com/emschu/oerc/internal/logging"
	"github.com/emschu/oerc/internal/model"
	"github.com/emschu/oerc/internal/store"
)

// Server carries the dependencies used by the HTTP handlers.
type Server struct {
	App   *app.App
	Store *store.Store
}

func (s *Server) logger() *logging.Logger {
	return s.App.Logger.WithoutEvents().With(logging.Fields{Component: "server"})
}

// New creates a server.
func New(a *app.App) *Server { return &Server{App: a, Store: a.Store} }

// StartServer runs the HTTP server until the context is cancelled.
func StartServer(ctx context.Context, a *app.App) error {
	logger := a.Logger.WithoutEvents().With(logging.Fields{Component: "server"})
	if a.Config.Debug {
		gin.SetMode(gin.DebugMode)
	} else {
		gin.SetMode(gin.ReleaseMode)
	}
	if err := a.SetupView(ctx); err != nil {
		return err
	}
	handler := New(a).Router()

	ip := net.ParseIP(a.Config.ServerHost)
	addr := fmt.Sprintf("%s:%d", a.Config.ServerHost, a.Config.ServerPort)
	if ip != nil && ip.To4() == nil {
		addr = fmt.Sprintf("[%s]:%d", a.Config.ServerHost, a.Config.ServerPort)
	}
	server := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			logger.Error(ctx, fmt.Sprintf("Server shutdown failed: %v", err))
		}
	}()
	logger.Info(ctx, fmt.Sprintf("Starting API server at http://%s", addr))
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("serve API: %w", err)
	}
	return nil
}

// Router registers all routes.
func (s *Server) Router() *gin.Engine {
	r := gin.New()
	r.RedirectTrailingSlash = true
	r.Use(gin.Logger(), gzip.Gzip(gzip.DefaultCompression))
	if len(s.App.Config.TrustedProxies) > 0 {
		if err := r.SetTrustedProxies(s.App.Config.TrustedProxies); err != nil {
			s.logger().Warn(context.Background(), fmt.Sprintf("Could not apply configured trusted proxies: %v", err))
		}
	} else if err := r.SetTrustedProxies(nil); err != nil {
		s.logger().Warn(context.Background(), fmt.Sprintf("Could not disable trusted proxies: %v", err))
	}
	r.Use(gin.Recovery())

	specFS, err := assets.SpecFS()
	if err != nil {
		s.logger().Error(context.Background(), fmt.Sprintf("Could not open embedded API specification: %v", err))
	} else {
		r.StaticFS("/spec", http.FS(specFS))
	}
	r.HandleMethodNotAllowed = true

	apiPrefix := "/api/v2"
	apiV2 := r.Group(apiPrefix)
	apiV2.Use(func(c *gin.Context) {
		origin := s.App.Config.AccessControlAllowOrigin
		if origin == "" {
			c.Header("Access-Control-Allow-Origin", "*")
		} else {
			c.Header("Access-Control-Allow-Origin", origin)
		}
		if strings.HasPrefix(c.FullPath(), apiPrefix+"/program") ||
			c.FullPath() == apiPrefix+"/log" ||
			strings.HasPrefix(c.FullPath(), apiPrefix+"/channel") {
			c.Header("Cache-Control", "public, max-age=36000")
		}
	})

	r.GET("/", func(c *gin.Context) { c.Redirect(http.StatusMovedPermanently, "/client") })
	r.GET("/ping", func(c *gin.Context) { c.Redirect(http.StatusMovedPermanently, "/api/v2/ping") })
	apiV2.GET("/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"data": "Pong", "date": time.Now()})
	})
	apiV2.GET("/status", s.getStatusHandler)
	apiV2.GET("/tv-shows", s.getTvShowsHandler)
	apiV2.GET("/channels", s.getChannelsHandler)
	apiV2.PUT("/channels", s.putChannelsHandler)
	apiV2.GET("/channel/:channel_id", s.getSingleChannelHandler)
	apiV2.GET("/program/yesterday", s.getProgramYesterdayHandler)
	apiV2.GET("/program/daily", s.getProgramTodayHandler)
	apiV2.GET("/program/tomorrow", s.getProgramTomorrowHandler)
	apiV2.GET("/program/daily/:channel_id", s.getDailyProgramWithChannelHandler)
	apiV2.GET("/program/tomorrow/:channel_id", s.getTomorrowProgramWithChannelHandler)
	apiV2.GET("/program/yesterday/:channel_id", s.getYesterdayProgramWithChannelHandler)
	apiV2.GET("/program", s.getProgramHandler)
	apiV2.GET("/program/entry/:id", s.getSingleProgramEntryHandler)
	apiV2.GET("/log", s.getLogEntriesHandler)
	apiV2.GET("/log/entry/:id", s.getSingleLogEntriesHandler)
	apiV2.GET("/recommendations", s.getRecommendationsHandler)
	apiV2.GET("/keywords", s.getKeywordsHandler)
	apiV2.GET("/search", s.getSearchHandler)
	apiV2.GET("/xmltv", s.getXMLTvHandler)

	if s.App.Config.ClientEnabled {
		clientFS, err := assets.ClientFS()
		if err != nil {
			s.logger().Error(context.Background(), fmt.Sprintf("Could not open embedded client: %v", err))
		} else {
			r.StaticFS("/client", http.FS(clientFS))
		}
	}
	return r
}

// Status builds the status response used by both the API and the CLI.
func Status(ctx context.Context, a *app.App) (*StatusResponse, error) {
	_ = ctx
	return New(a).getStatusResponse(ctx)
}

// StatusResponse is the public representation of the status view.
type StatusResponse struct {
	ChannelFamilyCount  uint64                 `json:"channel_family_count"`
	ChannelCount        uint64                 `json:"channel_count"`
	ProgramEntryCount   uint64                 `json:"program_entry_count"`
	TvShowCount         uint64                 `json:"tv_show_count"`
	ImageLinksCount     uint64                 `json:"image_links_count"`
	LogCount            uint64                 `json:"log_count"`
	RecommendationCount uint64                 `json:"recommendation_count"`
	SearchDaysInFuture  uint                   `json:"search_days_in_future"`
	Version             string                 `json:"version"`
	ServerDateTime      string                 `json:"server_date_time"`
	DataStartTime       string                 `json:"data_start_time"`
	DataEndTime         string                 `json:"data_end_time"`
	TvChannels          *[]model.Channel       `json:"tv_channels"`
	TvChannelFamilies   *[]model.ChannelFamily `json:"tv_channel_families"`
}

// ProgramResponse is the program API response.
type ProgramResponse struct {
	From             *time.Time            `json:"from"`
	To               *time.Time            `json:"to"`
	ChannelID        int64                 `json:"channel_id"`
	Size             int                   `json:"size"`
	ProgramEntryList *[]model.ProgramEntry `json:"program_list"`
}

// ChannelResponse is the channel API response.
type ChannelResponse struct {
	Data *[]model.Channel `json:"data"`
	Size int              `json:"size"`
}

// LogEntriesResponse is the paginated event log response.
type LogEntriesResponse struct {
	Elements   *[]model.LogEntry `json:"elements"`
	Size       int64             `json:"size"`
	Page       int64             `json:"page"`
	PageCount  int64             `json:"page_count"`
	PageSize   int64             `json:"page_size"`
	EntryCount int64             `json:"entry_count"`
}

// Error is the API error response.
type Error struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}
