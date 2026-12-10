<p align="center">
  <img src="app/static/icon.svg" alt="The Recipe Box logo" width="88" />
</p>

<h1 align="center">The Recipe Box</h1>

<p align="center">
  <strong>Your calm, self-hosted kitchen companion.</strong><br />
  A mobile-first recipe library, weekly meal planner, smart shopping list, and optional AI chef packed into a single ~10 MB Go binary.
</p>

---

## Why The Recipe Box?

Most self-hosted recipe managers feel like heavy enterprise apps requiring Postgres, multi-container Docker stacks, and hundreds of megabytes of RAM. Polished mobile apps lock your family recipes behind subscriptions and closed clouds. I wanted something with good LLM integration for things like shopping list consolidation and recipe importing, whether from a photo or from a web URL.

**The Recipe Box** takes a different approach:

- **Built for actual cooking, not data entry**: A warm, clutter-free PWA with a **"Tonight's dinner"** quick-launch card and a distraction-free **Cook Mode** featuring Screen Wake Lock, tap-to-start step timers, and a slide-up ingredients drawer.
- **Ridiculously lightweight**: A single static Go binary with embedded SQLite (FTS5) using **~10 MB of RAM**. Runs effortlessly on a Raspberry Pi or a tiny `64M` homelab container — no external database, no background queues, no fuss.
- **Practical AI, completely optional**: Snap a photo of a cookbook page, paste any recipe URL, chat with a chef grounded in *your* collection, or tidy up your shopping list with one tap. Works with **Google Gemini**, local **Ollama / OpenAI-compatible** models, or **100% offline** (`LLM_PROVIDER=none`).
- **Made for a real household**: No account management overhead or paywalls. Host it privately (e.g. via Tailscale), install it to your phone's Home Screen, and keep every device in the kitchen in sync in real time.

---

## Screenshots

| Recipe Library | Weekly Meal Planner |
| :---: | :---: |
| ![Recipe Library](docs/screenshots/library.png) | ![Weekly Meal Planner](docs/screenshots/planner.png) |

| Smart Shopping List | Step-by-Step Cook Mode |
| :---: | :---: |
| ![Smart Shopping List](docs/screenshots/groceries.png) | ![Step-by-Step Cook Mode](docs/screenshots/cook-mode.png) |

---

## Key Features

- **Recipe Library & Direct Sharing**: Instant full-text search, category & tag filtering, favourites, shareable `/recipes/<slug>` links with native mobile Share Sheet support, and Nextcloud Cookbook-compatible ZIP export.
- **One-Tap Recipe Import**: Paste any recipe URL (JSON-LD scraper with AI fallback) or snap a photo of a cookbook page or recipe card (vision extraction + optional styled hero photo generation).
- **Weekly Meal Planner**: Plan lunches and dinners with automatic serving scaling and a **"Tonight's dinner"** card right on the home screen.
- **Smart Shopping List**:
  - Generates a consolidated grocery list from your weekly plan, grouped by supermarket aisle with pantry staples separated.
  - **"Merge & clean"** combines duplicate ingredients across recipes, converts units cleanly, rounds fractional produce up to practical counts, turns garlic cloves into whole bulbs, and skips tap water. It will also merge synonyms like aubergine and eggplant.
- **Kitchen Cook Mode**: Big, readable step-by-step instructions, Screen Wake Lock so your phone stays awake, tap-to-start countdown timers with a floating timer bar, and a slide-up ingredients drawer.
- **AI Kitchen Chef**: Ask for dinner ideas based on what you already have or love to cook, with one-tap buttons to save recipes, schedule meals, or add groceries — resilient to mobile screen-locks.
- **Live Multi-Device Sync**: Server-Sent Events (SSE) keep phones, tablets, and desktops updated automatically — tick off an item in the supermarket and it updates everywhere.

---

## Quick Start

Prebuilt multi-arch (`linux/amd64` & `linux/arm64`) images are published to GitHub Container Registry — no cloning or compiling required.

### 10-Second Tryout (`docker run`)

Run offline immediately (no API key needed):

```bash
docker run -d --name recipebox \
  -p 127.0.0.1:8000:8000 \
  -v recipebox_data:/data \
  -e LLM_PROVIDER=none \
  ghcr.io/tstoddart/recipebox:latest
```

Open `http://127.0.0.1:8000` in your browser (or install to your phone's Home Screen as a PWA).

### Docker Compose (Recommended)

Save as `compose.yml` (or paste into Dockge / Portainer) and run `docker compose up -d`:

```yaml
services:
  recipebox:
    image: ghcr.io/tstoddart/recipebox:latest
    container_name: recipebox
    restart: unless-stopped
    ports:
      - "127.0.0.1:8000:8000"
    environment:
      # Choose: "gemini" (default), "openai" (Ollama/vLLM/OpenRouter/OpenAI), or "none" (offline)
      LLM_PROVIDER: gemini
      GEMINI_API_KEY: "your-key-here"
      LOCALE: UK                    # UK, US, EU, AU, etc.
      MEASUREMENT_SYSTEM: metric    # metric or imperial
    volumes:
      - recipebox_data:/data
    read_only: true
    cap_drop:
      - ALL
    security_opt:
      - no-new-privileges:true

volumes:
  recipebox_data:
```

<details>
<summary><strong>Podman Quadlet (1-file systemd setup with auto-updates)</strong></summary>

Save as `~/.config/containers/systemd/recipebox.container`:

```ini
[Unit]
Description=The Recipe Box
After=network-online.target

[Container]
ContainerName=recipebox
Image=ghcr.io/tstoddart/recipebox:latest
AutoUpdate=registry
UserNS=keep-id
ReadOnly=true
DropCapability=ALL
NoNewPrivileges=true
Volume=recipebox-data:/data:U,Z
PublishPort=127.0.0.1:8000:8000
Environment=LLM_PROVIDER=gemini
Secret=gemini_api_key,type=env,target=GEMINI_API_KEY

[Service]
Restart=always
MemoryMax=64M

[Install]
WantedBy=default.target
```

Then enable and start:

```bash
echo "your-gemini-api-key" | podman secret create gemini_api_key -
systemctl --user daemon-reload
systemctl --user enable --now recipebox
```

See [deploy/README.md](deploy/README.md) for local source builds and Tailscale Serve setup.

</details>

<details>
<summary><strong>Run from source (Go 1.27+)</strong></summary>

```bash
export GEMINI_API_KEY="your-key"   # or LLM_PROVIDER=openai / none
go run ./cmd/server
```

</details>

---

## AI Provider Configuration

The Recipe Box supports three provider modes via environment variables:

| Mode | Required Env Vars | Notes |
| --- | --- | --- |
| **Google Gemini** *(default)* | `GEMINI_API_KEY` (or `LLM_API_KEY`) | Uses `gemini-3.8-flash` for chat/vision, `gemini-3.5-flash-lite` for Merge & clean / URL extraction, and `gemini-nano-banana-2.1` for hero photos. |
| **OpenAI-Compatible** | `LLM_PROVIDER=openai`, `LLM_BASE_URL`, `LLM_MODEL` | Works with Ollama (`http://localhost:11434/v1`), vLLM, llama.cpp, LM Studio, OpenRouter, LiteLLM, and OpenAI. `LLM_API_KEY` is optional for local servers. Set `LLM_LITE_MODEL`, `LLM_VISION_MODEL`, and `LLM_IMAGE_MODEL` independently if desired. |
| **Offline / No AI** | `LLM_PROVIDER=none` | Disables chat, Merge & clean, and AI image generation; recipe library, URL JSON-LD import, planner, shopping list, and Cook Mode work 100% locally. |

> **Tip for Ollama users**: The Chef chat prompt includes a compact summary of your recipe collection (~3–5K tokens for ~100 recipes), so make sure your Ollama model is configured with at least an `8192`+ context window (`num_ctx`) for best results.

### Units & Localisation

| Variable | Default | Options |
| --- | --- | --- |
| `LOCALE` | `UK` | `UK`, `US`, `EU`, `AU`, etc. (controls supermarket ingredient names like *courgette* vs *zucchini*) |
| `MEASUREMENT_SYSTEM` | `metric` | `metric` (`g`, `kg`, `ml`, `L`, `°C`) or `imperial` (`oz`, `lbs`, `cups`, `°F`) |

---

## Security & Authentication

**The Recipe Box does not include multi-user accounts**, and should **not** be exposed directly to the public internet without protection.

Available security controls:
- **Optional Bearer-Token Auth (`API_TOKEN`)**: Off by default. Set `API_TOKEN` (or mount `/run/secrets/api_token`) to require `Authorization: Bearer <token>` on all `/api/*` endpoints (`/api/health` remains open for container healthchecks).
- **Per-IP Chat Rate Limiting (`CHAT_RATE_LIMIT_RPM`)**: Built-in token bucket on `POST /api/chat` (default `20` req/min per IP, burst `5`; set `0` to disable).
- **Tailscale Serve** *(recommended for private households)*: Zero open ports, automatic HTTPS, and Tailnet identity (`tailscale serve --bg --https=443 http://127.0.0.1:8000`) — see [deploy/README.md](deploy/README.md).
- **Cloudflare Tunnel + Cloudflare Access** *(recommended for custom domains)*: Zero open ports, automatic HTTPS on your own domain (e.g. `recipes.yourdomain.com`) with SSE support, and free Zero-Trust login (email OTP / Google / GitHub) in front of the app.
- **Reverse proxy with auth**: Authelia, Authentik, or Caddy/Nginx Basic Auth.

The container binds to `127.0.0.1:8000` by default in `docker-compose.yml` and runs with a read-only root filesystem, dropped Linux capabilities, non-root UID `1000`, `ReadHeaderTimeout: 5s`, and finite `WriteTimeout` (with SSE `/api/events` exempted).

---

## Architecture

```
.
├── cmd/server/          # Go entrypoint & graceful shutdown
├── internal/
│   ├── api/             # Chi HTTP router, REST handlers, SSE, SPA fallback
│   ├── config/          # Environment & Podman/Docker secret loading
│   ├── db/              # Pure-Go SQLite (WAL, FTS5, automated daily backups)
│   ├── events/          # SSE broadcast hub
│   ├── llm/             # Provider-agnostic AI layer (Gemini, OpenAI-compatible, Noop)
│   ├── models/          # Shared domain structs
│   ├── planner/         # Meal planner, ingredient parser, grocery aggregation
│   └── recipes/         # Recipe CRUD, JSON-LD scraper, image optimisation
├── app/static/          # PWA frontend (Alpine.js + pre-compiled Tailwind CSS)
├── deploy/              # Podman Quadlets & Tailscale Serve deployment guide
├── Dockerfile           # Multi-stage static Go + Alpine build
└── docker-compose.yml   # Local / homelab Docker Compose setup
```

---

## License

MIT — see [LICENSE](LICENSE).
