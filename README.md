# FastGroups

Open-source, WhatsApp-style **group chat** for communities: a group list, live group chat, and **image and video sharing**, built with **Go + [templ](https://templ.guide) + htmx + SQLite**. No AI, no external services.

**Live demo:** https://groups.fastsme.com

> **Synthetic data only.** Every person, group, message, image and video in the demo is invented or generated (`scripts/make_seed_media.sh` draws the pictures with ImageMagick and renders the clips with ffmpeg). No real people or personal data.

![FastGroups walkthrough](docs/demo/fastgroups-walkthrough.gif)

## Features

- Group list with last message, WhatsApp-style timestamps, unread badges and search
- Group chat with day separators, grouped bubbles, sender names and colours
- Share **images** (JPG, PNG, GIF, WebP) and **videos** (MP4, WebM, MOV) up to 50 MB, with preview, caption and upload progress; tap an image for a lightbox; videos stream with HTTP range requests
- Live delivery to everyone in the group over Server-Sent Events
- Group info drawer: description, shared media gallery, members and admins, leave group
- Create groups (name, icon, description, members); discover and join other groups
- Demo sign-in: pick a synthetic persona or join with your own name (no passwords, no e-mail)
- Mobile-first layout: list and chat are separate screens on phones, side by side on desktop
- Estonian UI and eesti.chat "talking stones" branding (Estonian blue `#0030DE`, stones with one square corner pointing at the speaker, `Aino → Verdana` type stack)

## Stack

| Layer | Choice |
| --- | --- |
| Server | Go 1.26+, `net/http` routing, one binary |
| Views | templ components (`ui_*.templ`), htmx for navigation, a small vanilla JS file for uploads and SSE |
| Data | SQLite via `modernc.org/sqlite` (pure Go, CGO-free), WAL mode |
| Media | Files on disk under `MEDIA_DIR` (default `/data/media`) |
| Deploy | Multi-stage Dockerfile → Coolify, persistent volume on `/data` |

## Run locally

```bash
go install github.com/a-h/templ/cmd/templ@v0.3.1100
templ generate
go run .                      # http://localhost:8080, data in ./data
go test ./...
```

First start seeds the synthetic demo into an empty database. Set `FASTGROUPS_SEED=0` to start empty.

| Env | Default | Purpose |
| --- | --- | --- |
| `PORT` / `ADDR` | `8080` | Listen address |
| `DATA_DIR` | `./data` (`/data` in Docker) | SQLite DB, media, session key |
| `FASTGROUPS_DB` | `$DATA_DIR/fastgroups.sqlite` | DB path |
| `MEDIA_DIR` | `$DATA_DIR/media` | Uploaded images and videos |
| `SESSION_SECRET` | random, kept in `$DATA_DIR/.session_secret` | Cookie signing key |
| `FASTGROUPS_SEED` | `1` | Seed synthetic data into an empty DB |
| `TZ_DISPLAY` | `Europe/Tallinn` | Time zone for timestamps |

## Deploy (Coolify)

`groups.fastsme.com` runs on coolify.fastsme.com as a Dockerfile app built from `main`, with a persistent volume mounted at `/data` and push-to-deploy via GitHub webhook. `scripts/coolify.py` drives it through the sibling [FastDevOps](https://github.com/predictivelabsai/FastDevOps) control plane (`validate | doctor | status | provision | env | deploy`); copy `.env.coolify.sample` to `.env` for the API token. Never commit real values.

## Screenshots and the GIF

```bash
pip install playwright && playwright install chromium
python scripts/screenshots.py --base http://localhost:8080 --out docs/demo/frames --upload
bash scripts/build_demo_gif.sh      # → docs/demo/fastgroups-walkthrough.gif
```

Frames live in `docs/demo/frames/`, the GIF in `docs/demo/` (same layout as FastSheets).

## Fonts

The UI asks for the Aino typeface first and falls back to Verdana/system UI. Aino font files are not bundled in this repository; install them locally or self-host them if your licence allows.

## Licence

MIT. See [LICENSE](LICENSE). htmx (`static/vendor/htmx.min.js`) is 0BSD.
