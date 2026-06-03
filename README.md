# hikbackup

Downloads recordings from a Hikvision NVR/DVR daily via the ISAPI HTTP interface.

## Requirements

- Hikvision NVR with **ISAPI enabled** (`System → Security → Web Authentication`)
- H.264+ (Smart Encoding) **disabled** on each camera (otherwise RTSP/download endpoints are restricted)
- Go 1.22+ (or use Docker)

## Build

```bash
go build -o hikbackup .
```

## Configuration

Copy `config.example.json` to `config.json` and fill in your NVR details:

| Field | Default | Description |
|-------|---------|-------------|
| `host` | — | NVR IP or hostname |
| `port` | `80` | HTTP port (`443` for HTTPS) |
| `username` | — | NVR admin username |
| `password` | — | NVR admin password |
| `channels` | `[1]` | List of channel numbers to download |
| `output_dir` | — | Where to save recordings |
| `state_file` | `state.json` | Tracks already-downloaded files |
| `days_back` | `1` | Days back to check (1 = yesterday) |
| `timezone` | `Local` | NVR timezone for display, e.g. `Europe/Moscow` |
| `max_results` | `100` | Results per ISAPI page |
| `use_https` | `false` | Use HTTPS instead of HTTP |
| `skip_tls_verify` | `false` | Skip TLS certificate verification |

## Usage

```bash
# Download yesterday's recordings (all channels in config)
./hikbackup -config config.json

# Download a specific date
./hikbackup -config config.json -date 2024-12-25

# Download last 7 days
# Set days_back: 7 in config.json, then:
./hikbackup -config config.json
```

## Output structure

```
/backup/nvr/
├── state.json
├── 2024-12-25/
│   ├── ch01_000000-010000.mp4
│   ├── ch01_010000-020000.mp4
│   └── ch02_000000-060000.mp4
└── 2024-12-26/
    └── ch01_000000-010000.mp4
```

## Cron (daily at 02:00)

```cron
0 2 * * * /usr/local/bin/hikbackup -config /etc/hikbackup/config.json >> /var/log/hikbackup.log 2>&1
```

## Docker

```bash
docker build -t hikbackup .
docker run --rm \
  -v /etc/hikbackup:/config:ro \
  -v /backup/nvr:/backup/nvr \
  hikbackup
```

## How it works

1. For each configured date range and channel, sends `POST /ISAPI/ContentMgmt/search` with a time window.
2. Paginates through results until all recordings are listed.
3. Skips recordings already present in `state.json`.
4. Downloads new recordings via `GET /ISAPI/ContentMgmt/download?playbackURI=…`.
5. Updates `state.json` after each successful download.

Authentication uses HTTP Digest (with Basic fallback). Track IDs follow the Hikvision convention: channel N → trackID `N01` (e.g., channel 1 → `101`, channel 2 → `201`).

## References

- [HikLoad (Python)](https://github.com/Tedyst/HikLoad)
- [hikvision-downloader (Python)](https://github.com/qb60/hikvision-downloader)
