<p align="center">
  <img src="app/static/icon.svg" alt="The Recipe Box logo" width="88" />
</p>

<h1 align="center">The Recipe Box</h1>

<p align="center">
  A self-hosted, mobile-first recipe library, weekly meal planner, smart shopping list, and AI kitchen assistant — built with a single-binary Go backend (~10 MB RSS, pure-Go SQLite with FTS5) and a warm, editorial PWA frontend.
</p>

---

## Features

- **Recipe Library & Direct Sharing**: Full-text search (SQLite FTS5), category & tag filtering, favourites, direct shareable `/recipes/<slug>` URLs with native mobile Share Sheet support, and Nextcloud Cookbook-compatible ZIP export.
- **One-Tap Recipe Import**: Paste any recipe URL (JSON-LD scraper with AI fallback) or snap a photo of a cookbook page / recipe card (multimodal vision extraction + optional styled hero photo generation).
- **Weekly Meal Planner**: Lunch & dinner scheduling with automatic serving scaling and a **"Tonight's dinner"** quick-launch card on the home screen.
- **Smart Shopping List**:
  - Builds a consolidated grocery list from your weekly plan, grouped by supermarket aisle with pantry staples separated.
  - **"Merge & clean"** merges duplicate ingredients across recipes, converts units cleanly, rounds fractional produce up to practical shopping counts, converts total garlic cloves into whole bulbs, and omits tap water.
- **Step-by-Step Kitchen Cook Mode**: Large readable steps, Screen Wake Lock so your phone stays awake, tap-to-start step countdown timers with a floating timer bar, and a slide-up Ingredients drawer.
- **AI Kitchen Chef**: Conversational meal planner grounded in your recipe collection with one-tap action buttons to save recipes, schedule meals, or add groceries — resilient to mobile screen-locks.
- **LLM-Agnostic**: Works out of the box with **Google Gemini**, any **OpenAI-compatible endpoint** (Ollama, vLLM, llama.cpp, LM Studio, LiteLLM, OpenRouter, OpenAI), or **completely offline (`LLM_PROVIDER=none`)**.
- **Real-Time Multi-Device Sync**: Server-Sent Events (SSE) keep phones, tablets, and desktops in sync automatically.

---

## Screenshots

| Recipe Library | Weekly Meal Planner |
| :---: | :---: |
| ![Recipe Library](docs/screenshots/library.png) | ![Weekly Meal Planner](docs/screenshots/planner.png) |

| Smart Shopping List | Step-by-Step Cook Mode |
| :---: | :---: |
| ![Smart Shopping List](docs/screenshots/groceries.png) | ![Step-by-Step Cook Mode](docs/screenshots/cook-mode.png) |

---

## Quick Start (Docker Compose)

```bash
cp deploy/mealplanner.env.example .env
# Edit .env with your LLM provider settings (or set LLM_PROVIDER=none for offline mode)
docker compose up -d --build
```

Open `http://127.0.0.1:8000` in your browser (or install to your phone's Home Screen as a PWA).

## Quick Start (Local Go)

Requires **Go 1.27+**:

```bash
export GEMINI_API_KEY="your-key"   # or configure LLM_PROVIDER=openai / none
go run ./cmd/server
```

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
- **Tailscale Serve** (zero open ports, automatic HTTPS, Tailnet identity) — see [deploy/README.md](deploy/README.md) for a full Podman Quadlet + Tailscale Serve guide.
- **Reverse proxy with auth** (Authelia, Authentik, Cloudflare Access, or Caddy/Nginx Basic Auth).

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
