package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
)

// Config holds all runtime settings loaded from a JSON file.
type Config struct {
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	Channels   []int  `json:"channels"`
	OutputDir  string `json:"output_dir"`
	StateFile  string `json:"state_file"`
	DaysBack   int    `json:"days_back"`
	Timezone   string `json:"timezone"`
	MaxResults int    `json:"max_results"`
	UseHTTPS   bool   `json:"use_https"`
	SkipTLS    bool   `json:"skip_tls_verify"`
}

func loadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %q: %w", path, err)
	}
	cfg := &Config{
		Port:       80,
		Channels:   []int{1},
		DaysBack:   1,
		MaxResults: 100,
		StateFile:  "state.json",
		Timezone:   "Local",
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	return cfg, nil
}

func (cfg *Config) baseURL() string {
	scheme := "http"
	if cfg.UseHTTPS {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s:%d", scheme, cfg.Host, cfg.Port)
}

func main() {
	configPath := flag.String("config", "config.json", "path to config file")
	dateStr := flag.String("date", "", "download specific date YYYY-MM-DD (default: yesterday)")
	flag.Parse()

	log.SetFlags(log.Ldate | log.Ltime)

	cfg, err := loadConfig(*configPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	loc := time.Local
	if cfg.Timezone != "" && cfg.Timezone != "Local" {
		var locErr error
		loc, locErr = time.LoadLocation(cfg.Timezone)
		if locErr != nil {
			log.Fatalf("timezone %q: %v", cfg.Timezone, locErr)
		}
	}

	state, err := loadState(cfg.StateFile)
	if err != nil {
		log.Fatalf("state: %v", err)
	}

	client := newDigestClient(cfg.Username, cfg.Password, cfg.SkipTLS)
	api := newISAPI(client, cfg.baseURL())

	var dates []time.Time
	now := time.Now().In(loc)

	if *dateStr != "" {
		t, parseErr := time.ParseInLocation("2006-01-02", *dateStr, loc)
		if parseErr != nil {
			log.Fatalf("parse date %q: %v", *dateStr, parseErr)
		}
		dates = []time.Time{t}
	} else {
		for i := 1; i <= cfg.DaysBack; i++ {
			dates = append(dates, now.AddDate(0, 0, -i))
		}
	}

	var totalDL, totalSkip int

	for _, date := range dates {
		dayStart := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, loc)
		dayEnd := time.Date(date.Year(), date.Month(), date.Day(), 23, 59, 59, 0, loc)

		log.Printf("=== %s ===", date.Format("2006-01-02"))

		for _, ch := range cfg.Channels {
			recs, searchErr := api.SearchAll(ch, dayStart, dayEnd, cfg.MaxResults)
			if searchErr != nil {
				log.Printf("  ch%d search: %v", ch, searchErr)
				continue
			}
			log.Printf("  ch%02d: %d recording(s) found", ch, len(recs))

			for _, rec := range recs {
				key := rec.Key()
				if state.Has(key) {
					totalSkip++
					continue
				}

				startLocal := rec.StartTime.In(loc)
				endLocal := rec.EndTime.In(loc)
				outPath := filepath.Join(
					cfg.OutputDir,
					startLocal.Format("2006-01-02"),
					fmt.Sprintf("ch%02d_%s-%s.mp4",
						ch,
						startLocal.Format("150405"),
						endLocal.Format("150405"),
					),
				)

				if mkErr := os.MkdirAll(filepath.Dir(outPath), 0755); mkErr != nil {
					log.Printf("    mkdir: %v", mkErr)
					continue
				}

				log.Printf("    [ch%02d] %s → %s …", ch,
					startLocal.Format("15:04:05"),
					endLocal.Format("15:04:05"),
				)

				n, dlErr := api.Download(rec, outPath)
				if dlErr != nil {
					log.Printf("    download: %v", dlErr)
					os.Remove(outPath)
					continue
				}

				state.Add(key, outPath, n)
				if saveErr := state.Save(cfg.StateFile); saveErr != nil {
					log.Printf("    save state: %v", saveErr)
				}
				totalDL++
				log.Printf("    done — %.1f MB", float64(n)/(1<<20))
			}
		}
	}

	log.Printf("Finished: %d downloaded, %d already present", totalDL, totalSkip)
}
