package main

import (
	"fmt"
	"os"
	"os/exec"
	"time"
)

// hikTimeFormat is the compact UTC format Hikvision expects in RTSP playback URLs.
const hikTimeFormat = "20060102T150405Z"

// buildRTSPURL constructs the Hikvision RTSP playback URL for a given channel and time range.
// Track ID convention: channel 1 → 101, channel 2 → 201, etc.
func buildRTSPURL(cfg *Config, channel int, start, end time.Time) string {
	trackID := channel*100 + 1
	return fmt.Sprintf("rtsp://%s:%s@%s:%d/Streaming/tracks/%d?starttime=%s&endtime=%s",
		cfg.Username,
		cfg.Password,
		cfg.Host,
		cfg.RTSPPort,
		trackID,
		start.UTC().Format(hikTimeFormat),
		end.UTC().Format(hikTimeFormat),
	)
}

// downloadRTSP uses ffmpeg to download an RTSP stream to destPath.
// It returns the size of the written file.
// ffmpeg must be installed and available in PATH.
func downloadRTSP(rtspURL, destPath string) (int64, error) {
	// -rtsp_transport tcp   — more reliable than UDP through NAT/firewalls
	// -c copy               — no re-encoding, just remux to MP4
	// -loglevel warning     — suppress progress spam
	// -y                    — overwrite if partial file exists
	cmd := exec.Command("ffmpeg",
		"-rtsp_transport", "tcp",
		"-i", rtspURL,
		"-c", "copy",
		"-loglevel", "warning",
		"-y",
		destPath,
	)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("ffmpeg exited: %w", err)
	}

	fi, err := os.Stat(destPath)
	if err != nil {
		return 0, err
	}
	// A file smaller than 1 KB is almost certainly an empty or error response.
	if fi.Size() < 1024 {
		return 0, fmt.Errorf("output file too small (%d bytes) — NVR may have no recording for this slot", fi.Size())
	}
	return fi.Size(), nil
}

