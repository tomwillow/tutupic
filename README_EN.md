# tutupic · Self-hosted LAN Photo Gallery

> Archive photos from your phone to your own server, browse and organize them in the browser with a native-gallery feel.

中文 [README](README.md) · English

[![Docker](https://img.shields.io/badge/Docker-compose-2496ED?logo=docker&logoColor=white)](https://www.docker.com/)
[![Go](https://img.shields.io/badge/Go-1.20-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Vue 3](https://img.shields.io/badge/Vue-3-42B883?logo=vuedotjs&logoColor=white)](https://vuejs.org/)
[![SQLite](https://img.shields.io/badge/SQLite-003B57?logo=sqlite&logoColor=white)](https://www.sqlite.org/)

---

## 📸 Screenshots

| Timeline (grouped by date) | File view (directory tree) |
|:---:|:---:|
| ![Timeline](doc/screenshots/01-timeline.png) | ![File view](doc/screenshots/02-file-root.png) |

| File view (media files) | Settings |
|:---:|:---:|
| ![File view media](doc/screenshots/03-file-demo.png) | ![Settings](doc/screenshots/04-settings.png) |

| Photo viewer |
|:---:|
| ![Viewer](doc/screenshots/05-viewer.png) |

> Screenshots use royalty-free sample photos; folder names are redacted.

---

## Why tutupic

Phone photo libraries grow fast. Cloud galleries either raise privacy concerns or charge by capacity. tutupic keeps everything on **your own server**, accessible from any browser. No login, no bloat — just archive, browse, and organize done well.

Design philosophy:

- **The filesystem is the single source of truth.** Photos live untouched in folders; the DB is only an index cache. Delete the DB and rescan anytime — your photos remain.
- **No import, no lock-in.** No private format, no derived files written into your photo tree.
- **One small container.** Backend + frontend + SQLite in a single image (with HEIC/video decoding dependencies); one command to run.

---

## ✨ Features

- **Timeline**: grouped by EXIF capture time, native-gallery feel, per-album browsing, infinite scroll.
- **File view**: real directory tree, all file types treated equally, breadcrumb navigation, long-press multi-select with batch move / rename / delete.
- **Photo viewer**: light / immersive dark modes, swipe navigation, pinch-to-zoom originals, auto-locate the current photo on return; CR2/HEIC/HEIF via on-demand full-size derived JPG, videos streamed without transcoding.
- **Upload**: upload to a chosen folder (defaults to "Unsorted"), chunked + resumable for large files, hash-based duplicate detection — you decide whether to skip or keep.
- **Recycle bin**: delete = move to a hidden trash, restore or empty anytime, never physical removal.
- **External change tracking**: inotify + startup full scan — external changes from mapped drives or other services are picked up automatically.

---

## ⚖️ Comparison

| Aspect | tutupic | Immich | PhotoPrism | Synology Photos | Google Photos |
|---|---|---|---|---|---|
| Focus | Lightweight LAN gallery | Self-hosted manager | AI-powered archive | Built into NAS | Public cloud |
| Deployment | Single container, no external services | Multi-container + Redis/DB | Multi-container + MariaDB | One-click on NAS | None |
| Auth | ❌ Single-user, no login | ✅ Multi-user | ✅ Multi-user | ✅ Multi-user | ✅ Accounts |
| Source of truth | Filesystem | Database | Database | Database | Cloud |
| File ops | ✅ Move/rename/delete | Partial | Partial | ✅ Yes | Limited |
| RAW / CR2 | ✅ via dcraw | ✅ | ✅ | ✅ | Partial |
| AI face / map | ❌ Planned | ✅ | ✅ | ✅ | ✅ |
| Data sovereignty | ✅ All local | ✅ All local | ✅ All local | ✅ All local | ❌ In cloud |

> The trade-off: by *not* doing multi-user, AI, or sync clients, tutupic stays tiny and keeps the filesystem as the single source of truth.

---

## 🚀 Quick Start

Prerequisites: a Linux server (Ubuntu 22.04+), Docker + Docker Compose.

1. Clone the repo:
   ```bash
   git clone git@github.com:tomwillow/tutupic.git
   cd tutupic
   ```
2. Prepare config:
   ```bash
   cp config/config.example.json config/config.json
   # Edit config.json to confirm paths; default photo mount is in docker-compose.yml
   ```
3. Deploy:
   ```bash
   bash scripts/deploy.sh
   ```
4. Open `http://<server-ip>:1025` in a browser. The first indexing run happens in the background.

> Default port: **1025**. `config/` and `data/` are the two visible mount directories at the project root. After editing `config.json`, run `docker compose restart tutupic` to apply.

---

## 🏗️ Architecture

```
tutupic/
├── docker-compose.yml        # single-container orchestration, mounts declared centrally
├── Dockerfile                # Go + Vue dist + dcraw in one image
├── config/
│   ├── config.example.json   # config template
│   └── config.json           # active config (gitignored)
├── data/                     # persistence: db + cache + trash
│   ├── tutupic.db            # SQLite index (WAL trio)
│   ├── cache/                # thumbnail cache (hashed folders)
│   └── trash/                # recycle bin (by date)
├── backend/                  # Go (Gin): index / thumbnails / API
├── frontend/                 # Vue 3 (Vite): three views + viewer
├── doc/                      # requirements doc + screenshots
└── scripts/                  # deploy.sh
```

- **Backend**: Go 1.20 + Gin, SQLite index (`assets` / `tasks` / `settings`), inotify for external changes, dcraw for CR2 and heif-convert for HEIC/HEIF.
- **Frontend**: Vue 3 + Vite, no router library (view state in URL query, layered back navigation + refresh restore).
- **Source of truth**: the `photos_root` directory itself; DB, thumbnail cache, and trash all live in `data/` — one directory to back up.

---

## ⚙️ Config & Ops

Key options in `config/config.json`:

| Field | Meaning | Default |
|---|---|---|
| `photos_root` | Photo root dir (container path) | `/data/photos` |
| `cache_dir` | Thumbnail cache dir | `/data/cache` |
| `trash_dir` | Recycle bin dir (same mount as photos for instant mv) | `/data/photos/.tutupic_trash` |
| `db_path` | SQLite index path | `/data/tutupic.db` |
| `listen` | Listen address | `0.0.0.0:1025` |
| `thumb_sizes` | Thumbnail sizes | `[320, 1024]` |
| `media_exts` | Recognized media extensions | jpg/png/heic/cr2/mp4… |
| `cr2_tool` | CR2 conversion tool | `dcraw` |

Commands:

```bash
bash scripts/deploy.sh                    # build + start + health check
bash scripts/deploy.sh --rebuild-index    # delete DB and full reindex (destructive)
docker compose logs -f tutupic            # follow logs
docker compose restart tutupic            # apply config.json changes
```

---

## 🚧 Limitations & Non-goals

- Single-user, no login, no permissions — designed for LAN use.
- No built-in backup — back up your photos at the server level.
- Not included: sync client, native share, favorites, editing / AI, casting.
- Map / people / AI views are planned (DB already stores full EXIF JSON).
- Videos are streamed without transcoding (`<video>` + HTTP Range); width/height fields are currently 0.

---

## 🗺️ Roadmap

- [ ] Map view from EXIF GPS
- [ ] People view
- [ ] Favorites & tags
- [ ] AI features (planned)

---

## 📄 License

This project is licensed under the [MIT License](LICENSE).
