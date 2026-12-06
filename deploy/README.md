# Homelab Deployment Guide: The Recipe Box

This guide explains how to deploy **The Recipe Box** PWA on your homelab server using **Podman Quadlets** (`.build`, `.container`, `.volume`), **Podman Secrets**, and **Tailscale Serve** for secure household HTTPS access.

---

## 1. Prerequisites on Homelab Server
* **Podman (v4.5+)**: Includes Quadlet `.build` support and Podman Secrets.
* **Tailscale**: Installed on the homelab host and connected to your private Tailnet.

---

## 2. Store Your AI API Key (and Optional Auth Token) in Podman Secrets

Instead of storing API keys in plaintext files, use **Podman Secrets** so systemd injects them directly into the container in-memory:

```bash
# Default (Google Gemini):
echo "your-actual-gemini-api-key-here" | podman secret create gemini_api_key -

# Optional: enable bearer-token auth on /api/* endpoints:
# echo "a-long-random-token" | podman secret create api_token -

# Verify secrets exist (contents are encrypted/masked)
podman secret ls
```

> **Using Ollama, vLLM, OpenRouter, OpenAI, or Offline Mode?**
> You can skip `gemini_api_key` and instead set `Environment=LLM_PROVIDER=openai` + `Environment=LLM_BASE_URL=...` + `Environment=LLM_MODEL=...` (or `Environment=LLM_PROVIDER=none` for offline mode) inside `gemini-chef.container`. See [mealplanner.env.example](mealplanner.env.example) for all options.

---

## 3. Install Podman Quadlets (`.build`, `.container`, `.volume`)

Copy the project repository to your homelab server (e.g. `~/playground/gemini-chef`):

```bash
# Create user Quadlet systemd directory
mkdir -p ~/.config/containers/systemd/

# Copy Quadlet definitions
cp deploy/gemini-chef.volume ~/.config/containers/systemd/
cp deploy/gemini-chef.build ~/.config/containers/systemd/
cp deploy/gemini-chef.container ~/.config/containers/systemd/
```

### How the Quadlet Files Work Together:
1. **`gemini-chef.volume`**: Defines the persistent `/data` storage volume for your SQLite database, backups, and recipe images.
2. **`gemini-chef.build`**: Instructs systemd / Podman to automatically build the container image from the `Dockerfile` in your project folder.
3. **`gemini-chef.container`**: Defines the systemd service, binds the persistent volume, attaches the `gemini_api_key` Podman secret, publishes strictly on `127.0.0.1:8000`, and enforces defense-in-depth security policies:
   - **`ReadOnly=true`**: Read-only container rootfs prevents arbitrary file modification or script dropping.
   - **`DropCapability=ALL`**: Drops all Linux capabilities from the container.
   - **`NoNewPrivileges=true`**: Blocks privilege escalation via setuid binaries.
   - **`UserNS=keep-id` & Non-root user**: Container executes as unprivileged `appuser` (UID 1000) matching host file ownership.
   - **Cgroup resource limits**: `MemoryMax=64M`, `MemoryHigh=48M`, `CPUQuota=200%`, and `TasksMax=64` enforce ultra-lean resource consumption.
   - **Native Health Checks**: `HealthCmd` regularly monitors API availability directly via Podman and systemd.

---

## 4. Enable and Start the Systemd Service

Because Quadlet generates native systemd units, you control the app using standard `systemctl`:

```bash
# Reload systemd to parse the new Quadlet files
systemctl --user daemon-reload

# Start the service (this will build the container on first run)
systemctl --user start gemini-chef

# Check logs / build status
systemctl --user status gemini-chef
journalctl --user -u gemini-chef -f

# Enable auto-start on boot (with lingering for rootless user)
systemctl --user enable gemini-chef
loginctl enable-linger $USER
```

---

## 5. Expose as a Tailscale HTTPS App

Instead of raw port forwarding or insecure HTTP, use **Tailscale Serve** to publish the app with automatic HTTPS certificates and Tailnet authentication:

```bash
# Route your Tailnet's HTTPS traffic directly to the local Meal Planner service
tailscale serve --bg --https=443 http://127.0.0.1:8000
```

To verify the Tailscale Serve status:
```bash
tailscale serve status
```

Now your app is securely accessible at:
```
https://<your-server-name>.<your-tailnet-name>.ts.net
```

---

## 6. Installing the Mobile App (PWA)

### On iPhone / iPad (Safari)
1. In Safari, navigate to `https://<your-server-name>.<your-tailnet-name>.ts.net`.
2. Tap the **Share** button (box with upward arrow).
3. Scroll down and tap **"Add to Home Screen"**.
4. The app installs with its custom icon, runs in full-screen standalone mode, and appears in your iOS Share Sheet for 1-tap recipe importing.

### On Android (Chrome)
1. In Chrome, open your Tailscale URL.
2. Tap the three dots menu $\rightarrow$ **"Install App"** (or **"Add to Home Screen"**).

---

## 7. Useful Homelab Maintenance Commands

### Rebuilding After Code Updates
```bash
# Pull changes, build and restart
git pull
systemctl --user start gemini-chef-build.service
systemctl --user restart gemini-chef.service
```

### Rotating the API Key
```bash
podman secret rm gemini_api_key
echo "new-api-key" | podman secret create gemini_api_key -
systemctl --user restart gemini-chef.service
```

### 1-Click Backups & Data Export
* **Daily Rolling Backups**: Automatically saved in the volume at `/data/backups/`.
* **Export All Recipes**: Visit `https://.../api/recipes/export/zip` from your browser to download a full Nextcloud Cookbook standard zip archive.
