package main

import (
	"crypto/rand"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Recording is a single segment found on the NVR.
type Recording struct {
	TrackID     string
	StartTime   time.Time
	EndTime     time.Time
	PlaybackURI string
}

// Key returns a stable, unique identifier used for state deduplication.
func (r Recording) Key() string {
	return fmt.Sprintf("%s|%s|%s",
		r.TrackID,
		r.StartTime.UTC().Format(time.RFC3339),
		r.EndTime.UTC().Format(time.RFC3339),
	)
}

// ------- ISAPI XML request / response types -------

type cmSearchDescription struct {
	XMLName              xml.Name     `xml:"CMSearchDescription"`
	Xmlns                string       `xml:"xmlns,attr"`
	SearchID             string       `xml:"searchID"`
	TrackIDList          trackIDList  `xml:"trackIDList"`
	TimeSpanList         timeSpanList `xml:"timeSpanList"`
	MaxResults           int          `xml:"maxResults"`
	SearchResultPosition int          `xml:"searchResultPosition"`
	MetadataList         metadataList `xml:"metadataList"`
}

type trackIDList struct {
	IDs []string `xml:"trackID"`
}

type timeSpanList struct {
	Spans []timeSpan `xml:"timeSpan"`
}

type timeSpan struct {
	StartTime string `xml:"startTime"`
	EndTime   string `xml:"endTime"`
}

type metadataList struct {
	Descriptor string `xml:"metadataDescriptor"`
}

type cmSearchResult struct {
	XMLName            xml.Name          `xml:"CMSearchResult"`
	ResponseStatusStrg string            `xml:"responseStatusStrg"`
	NumOfMatches       int               `xml:"numOfMatches"`
	TotalMatches       int               `xml:"totalMatches"`
	MatchList          []searchMatchItem `xml:"matchList>searchMatchItem"`
}

type searchMatchItem struct {
	TrackID   string               `xml:"trackID"`
	TimeSpan  timeSpan             `xml:"timeSpan"`
	MediaDesc mediaSegmentDescr    `xml:"mediaSegmentDescriptor"`
}

type mediaSegmentDescr struct {
	PlaybackURI string `xml:"playbackURI"`
}

type pageResult struct {
	Items        []Recording
	TotalMatches int
}

// ------- ISAPI client -------

// ISAPI wraps the Hikvision ISAPI HTTP endpoints.
type ISAPI struct {
	search   *digestClient // short timeout
	download *digestClient // no timeout (large files)
	baseURL  string
}

func newISAPI(c *digestClient, baseURL string) *ISAPI {
	skipTLS := false
	if tr, ok := c.http.Transport.(*http.Transport); ok && tr.TLSClientConfig != nil {
		skipTLS = tr.TLSClientConfig.InsecureSkipVerify
	}
	return &ISAPI{
		search:   c,
		download: newDownloadClient(c.username, c.password, skipTLS),
		baseURL:  baseURL,
	}
}

// SearchAll returns all recordings for the given channel and time window,
// automatically paging through results when the NVR returns partial pages.
// channel: 1-based channel number (maps to trackID = channel*100+1).
func (api *ISAPI) SearchAll(channel int, start, end time.Time, pageSize int) ([]Recording, error) {
	trackID := fmt.Sprintf("%d01", channel)
	var all []Recording
	position := 0

	for {
		page, err := api.searchPage(trackID, start, end, pageSize, position)
		if err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if len(page.Items) == 0 || len(all) >= page.TotalMatches {
			break
		}
		position += len(page.Items)
	}
	return all, nil
}

func (api *ISAPI) searchPage(trackID string, start, end time.Time, maxResults, position int) (*pageResult, error) {
	// Try the standard ISAPI namespace first; fall back to Hikvision-specific namespace.
	namespaces := []string{
		"http://www.isapi.org/ver20/XMLSchema",
		"http://www.hikvision.com/ver20/XMLSchema",
	}
	for _, ns := range namespaces {
		page, err := api.searchPageWithNS(ns, trackID, start, end, maxResults, position)
		if err != nil {
			return nil, err
		}
		// "NO MATCHES" is a valid response; anything else that looks like an error body means
		// the namespace was wrong — try the next one.
		if page.TotalMatches > 0 || len(page.Items) > 0 {
			return page, nil
		}
		// If we get 0 matches legitimately from the first NS we trust it and stop.
		return page, nil
	}
	return &pageResult{}, nil
}

func (api *ISAPI) searchPageWithNS(ns, trackID string, start, end time.Time, maxResults, position int) (*pageResult, error) {
	reqBody := cmSearchDescription{
		Xmlns:    ns,
		SearchID: newUUID(),
		TrackIDList: trackIDList{
			IDs: []string{trackID},
		},
		TimeSpanList: timeSpanList{
			Spans: []timeSpan{{
				StartTime: start.UTC().Format(time.RFC3339),
				EndTime:   end.UTC().Format(time.RFC3339),
			}},
		},
		MaxResults:           maxResults,
		SearchResultPosition: position,
		MetadataList: metadataList{
			Descriptor: "//recordType.meta.std-cgi.com",
		},
	}

	bodyBytes, err := xml.MarshalIndent(reqBody, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal search xml: %w", err)
	}
	bodyBytes = append([]byte(xml.Header), bodyBytes...)

	resp, err := api.search.Post(api.baseURL+"/ISAPI/ContentMgmt/search", bodyBytes)
	if err != nil {
		return nil, fmt.Errorf("post search: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("search HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}

	var result cmSearchResult
	if err := xml.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode search response: %w", err)
	}

	// "NO MATCHES" is normal when there are no recordings for the period.
	if result.ResponseStatusStrg != "OK" && result.NumOfMatches == 0 {
		return &pageResult{TotalMatches: 0}, nil
	}

	var recs []Recording
	for _, item := range result.MatchList {
		s, err := parseHikTime(item.TimeSpan.StartTime)
		if err != nil {
			continue
		}
		e, err := parseHikTime(item.TimeSpan.EndTime)
		if err != nil {
			continue
		}
		recs = append(recs, Recording{
			TrackID:     item.TrackID,
			StartTime:   s,
			EndTime:     e,
			PlaybackURI: item.MediaDesc.PlaybackURI,
		})
	}

	return &pageResult{
		Items:        recs,
		TotalMatches: result.TotalMatches,
	}, nil
}

// Download fetches a recording from the NVR and saves it to destPath.
// It returns the number of bytes written.
func (api *ISAPI) Download(rec Recording, destPath string) (int64, error) {
	dlURL := api.baseURL + "/ISAPI/ContentMgmt/download?playbackURI=" + url.QueryEscape(rec.PlaybackURI)

	resp, err := api.download.Get(dlURL)
	if err != nil {
		return 0, fmt.Errorf("http get: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return 0, fmt.Errorf("download HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}

	f, err := os.Create(destPath)
	if err != nil {
		return 0, fmt.Errorf("create file: %w", err)
	}
	defer f.Close()

	return io.Copy(f, resp.Body)
}

// ------- helpers -------

func newUUID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func parseHikTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	formats := []string{
		time.RFC3339,           // 2006-01-02T15:04:05Z07:00
		"2006-01-02T15:04:05", // no timezone
	}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognised time %q", s)
}
