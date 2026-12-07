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
	"bufio"

	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"time"

	"github.com/pkg/profile"
	"github.com/urfave/cli/v2"
	_ "net/http/pprof"

	"github.com/emschu/oerc/internal/app"
	"github.com/emschu/oerc/internal/assets"
	"github.com/emschu/oerc/internal/config"
	"github.com/emschu/oerc/internal/fetch"
	"github.com/emschu/oerc/internal/server"
)

func main() {
	cliApp := &cli.App{
		Name:                 "oerc",
		Usage:                "Command line tool to manage the oerc application",
		Description:          "Fetch, view and search TV program data of public-law stations in Germany, Switzerland and Austria",
		EnableBashCompletion: false,
		Version:              app.Version + ", License: AGPLv3, https://github.com/emschu/oerc",
		Compiled:             time.Now(),
		Flags: []cli.Flag{
			&cli.PathFlag{Name: "config", Usage: "Path to the yaml configuration file", DefaultText: "~/.oerc.yaml", Aliases: []string{"c"}, TakesFile: true},
			&cli.BoolFlag{Name: "verbose", Usage: "Verbose log output"},
		},
		Commands: []*cli.Command{
			{
				Name: "fetch", Aliases: []string{"f"}, Usage: "Get latest data",
				Action: func(c *cli.Context) error {
					defer profileIfEnabled(c)()
					a, err := startup(c)
					if err != nil {
						return err
					}
					defer a.Close()
					return a.Fetch(c.Context)
				},
			},
			{
				Name: "fetch-range", Aliases: []string{"fr"}, Usage: "Fetch a specific date range",
				Flags: []cli.Flag{
					&cli.TimestampFlag{Name: "from", Usage: "Data range start date, YYYY-MM-DD", Layout: "2006-01-02"},
					&cli.TimestampFlag{Name: "to", Usage: "Data range end date, YYYY-MM-DD", Layout: "2006-01-02"},
				},
				Action: func(c *cli.Context) error {
					defer profileIfEnabled(c)()
					start, end := c.Timestamp("from"), c.Timestamp("to")
					if start == nil || end == nil {
						return fmt.Errorf("invalid date range start or end given")
					}
					a, err := startup(c)
					if err != nil {
						return err
					}
					defer a.Close()
					return a.FetchRange(c.Context, *start, *end)
				},
			},
			{
				Name: "status", Aliases: []string{"s"}, Usage: "Show some of the app's status information",
				Action: func(c *cli.Context) error {
					a, err := startup(c)
					if err != nil {
						return err
					}
					defer a.Close()
					if err := a.SetupView(c.Context); err != nil {
						return err
					}
					response, err := server.Status(c.Context, a)
					if err != nil {
						return err
					}
					response.TvChannels = nil
					response.TvChannelFamilies = nil
					encoded, err := json.MarshalIndent(response, "", "\t")
					if err != nil {
						return err
					}
					log.Printf("%s\n", string(encoded))
					log.Printf("Total request counter: %s\n", a.Store.GetSetting(c.Context, "general_request_counter").Value)
					return nil
				},
			},
			{
				Name: "server", Aliases: []string{"sv"}, Usage: "Start webserver with oerc API and an embedded browser client",
				Action: func(c *cli.Context) error {
					a, err := startup(c)
					if err != nil {
						return err
					}
					defer a.Close()
					log.Printf("Trying to start server at http://%s:%d ...\n", a.Config.ServerHost, a.Config.ServerPort)
					return server.StartServer(c.Context, a)
				},
			},
			{
				Name: "init", Aliases: []string{"i"}, Usage: "Initial database and configuration setup check",
				Action: func(c *cli.Context) error {
					cfg, err := initialConfig(c)
					if err != nil {
						return err
					}
					a, err := app.New(*cfg)
					if err != nil {
						return err
					}
					return a.Close()
				},
			},
			{
				Name: "search", Aliases: []string{"sc"}, Usage: "Search program data and create recommendations",
				Action: func(c *cli.Context) error {
					a, err := startup(c)
					if err != nil {
						return err
					}
					defer a.Close()
					return a.Search(c.Context)
				},
			},
			{
				Name: "clear", Usage: "Clear the database. Be careful!",
				Subcommands: []*cli.Command{
					clearCommand("log", "Clears all logs", "logs"),
					clearCommand("recommendations", "Clears all recommendations", "recommendations"),
					clearCommand("recommendations-old", "Clears old recommendations", "recommendations-old"),
					clearCommand("overlaps", "Reset overlap status of all program items", "overlaps"),
				},
				Flags: []cli.Flag{&cli.BoolFlag{Name: "force", Aliases: []string{"f"}}},
				Action: func(c *cli.Context) error {
					return runClear(c, "all")
				},
			},
			{
				Name: "full-overlap-check", Usage: "Run overlap check on all program entries. Could take very long.",
				Action: func(c *cli.Context) error {
					a, err := startup(c)
					if err != nil {
						return err
					}
					defer a.Close()
					return a.FindOverlapsGlobal(c.Context)
				},
			},
			{
				Name: "overlap-check", Usage: "Run overlap check on currently fetched time range",
				Action: func(c *cli.Context) error {
					a, err := startup(c)
					if err != nil {
						return err
					}
					defer a.Close()
					return a.FindOverlaps(c.Context, fetch.NewDefaultWindow(a.Config))
				},
			},
			{
				Name: "xmltv", Usage: "Export program entry database to xmltv format",
				Flags: []cli.Flag{
					&cli.TimestampFlag{Name: "from", Usage: "Data range start date, YYYY-MM-DD", Layout: "2006-01-02"},
					&cli.TimestampFlag{Name: "to", Usage: "Data range end date, YYYY-MM-DD", Layout: "2006-01-02"},
				},
				Action: func(c *cli.Context) error {
					a, err := startup(c)
					if err != nil {
						return err
					}
					defer a.Close()
					start := time.Now().Truncate(24 * time.Hour)
					if c.Timestamp("from") != nil {
						start = *c.Timestamp("from")
					}
					end := start.Add(7 * 24 * time.Hour)
					if c.Timestamp("to") != nil {
						end = *c.Timestamp("to")
					}
					log.Printf("Exporting XMLTV data from %s to %s\n", start.Format("2006-01-02"), end.Format("2006-01-02"))
					content, err := a.ExportXMLTV(c.Context, start, end)
					if err != nil {
						return err
					}
					writer := bufio.NewWriter(os.Stdout)
					defer writer.Flush()
					_, err = writer.WriteString(content)
					return err
				},
			},
		},
	}
	sort.Sort(cli.FlagsByName(cliApp.Flags))
	sort.Sort(cli.CommandsByName(cliApp.Commands))
	if err := cliApp.Run(os.Args); err != nil {
		log.Fatal(err)
	}
}

func clearCommand(name, usage, scope string) *cli.Command {
	return &cli.Command{
		Name: name, Usage: usage,
		Flags:  []cli.Flag{&cli.BoolFlag{Name: "force", Aliases: []string{"f"}}},
		Action: func(c *cli.Context) error { return runClear(c, scope) },
	}
}

func runClear(c *cli.Context, scope string) error {
	if !c.Bool("force") {
		log.Printf("Please set the '--force=true' flag to confirm.\n")
		return nil
	}
	a, err := startup(c)
	if err != nil {
		return err
	}
	defer a.Close()
	return a.Clear(c.Context, scope)
}

func startup(c *cli.Context) (*app.App, error) {
	cfg, _, err := config.Load(c.Path("config"), false)
	if err != nil {
		return nil, err
	}
	if err := cfg.Verify(); err != nil {
		return nil, fmt.Errorf("invalid configuration: %w", err)
	}
	if c.Bool("verbose") {
		cfg.Debug = true
	}
	return app.New(*cfg)
}

func initialConfig(c *cli.Context) (*config.AppConfig, error) {
	cfg, found, err := config.Load(c.Path("config"), true)
	if err != nil {
		return nil, err
	}
	if found {
		if err := cfg.Verify(); err != nil {
			return nil, fmt.Errorf("invalid configuration: %w", err)
		}
		return cfg, nil
	}
	defaultPath, err := config.DefaultPath()
	if err != nil {
		return nil, err
	}
	content, err := assets.DefaultConfig()
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(defaultPath, content, 0600); err != nil {
		return nil, fmt.Errorf("create default configuration at %s: %w", defaultPath, err)
	}
	log.Printf("Created default configuration at '%s'.\n", defaultPath)
	cfg, _, err = config.Load(defaultPath, false)
	if err != nil {
		return nil, err
	}
	if err := cfg.Verify(); err != nil {
		return nil, fmt.Errorf("invalid configuration: %w", err)
	}
	return cfg, nil
}

func profileIfEnabled(c *cli.Context) func() {
	cfg, found, err := config.Load(c.Path("config"), true)
	if err != nil || !found || !cfg.ProfilingEnabled {
		return func() {}
	}
	go func() {
		if err := http.ListenAndServe("127.0.0.1:9999", nil); err != nil {
			log.Printf("profiling endpoint: %v\n", err)
		}
	}()
	p := profile.Start(profile.MemProfile)
	return p.Stop
}
