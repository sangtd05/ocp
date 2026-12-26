# OCP backend

Backend for static OpenCloud provider tool apps. It serves each app as plain static files under one URL prefix, exposes a small registry API, and installs/updates apps from GitHub release assets without touching OpenCloud.

OpenCloud stays responsible for auth and routing. The backend holds no secrets and no user data: it only serves static bundles and metadata that are public anyway.

![Screenshot](picture.png)

## Layout

```
cmd/ocp/                cli entrypoint (serve, update, version)
internal/manifest/      ocp.json parsing and validation
internal/registry/      scans the apps directory
internal/server/        http handlers for api and static apps
internal/updater/       GitHub release updater (digest verified, backups)
deploy/Dockerfile       static binary image
deploy/sources.conf     app id -> repo -> asset regex
compose.yml             podman compose stack
examples/hello/         minimal static app
```

## App format

A static app is one directory containing `ocp.json` and its built web assets.

```json
{
  "id": "drawio",
  "name": "draw.io",
  "version": "1.0.0",
  "kind": "tool",
  "description": "Diagram editor",
  "entry": "index.html",
  "mimes": ["application/x-drawio", "image/svg+xml"],
  "icon": "icon.svg"
}
```

Required fields: `id`, `name`, `version`. `kind` defaults to `tool` and must be `tool` for this backend. `entry` defaults to `index.html` and must be a relative path inside the app directory. `mimes` and `icon` are optional.

An app can declare where its own releases come from:

```json
{
  "release": {
    "repo": "storytold/wordcraft",
    "asset": "^wordcraft-web-[0-9][^/]*\\.zip$"
  }
}
```

When present, the updater discovers the app from its manifest on every check, so such an app updates itself without an entry in `sources.conf`.

Apps are served at `/ocp/apps/<id>/`. Requests for a missing path without a file extension that accept `text/html` fall back to the entry file, so client side routes work. Any path segment starting with a dot is refused, including `.ocp-release`.

## API

```
GET /ocp/api/healthz        {"status":"ok","version":"..."}
GET /ocp/api/apps           {"apps":[...]}
GET /ocp/api/apps/<id>      {"app":{...}}
GET /ocp/api/updates/check  {"apps":[...]} with latest release and update status
POST /ocp/api/updates/apply {"ids":["..."],"all":false,"force":false} -> {"results":[...]}
```

The update endpoints require the `X-Remote-User` header injected by the protected OpenCloud proxy route.

Each app entry contains the manifest fields plus `url` (`/ocp/apps/<id>/`) and `release` (the installed release stamp, empty when installed by hand).

## Updating from GitHub releases

Each line of `sources.conf` maps one app to a repo and an asset name regex:

```
drawio|sangtd05/drawio|^drawio-[0-9.]+\.zip$
wordcraft|storytold/wordcraft|^wordcraft-web-[0-9][^/]*\.zip$|name=WordCraft;entry=index.html;mimes=application/vnd.openxmlformats-officedocument.wordprocessingml.document
```

The optional fourth field carries metadata used when the release archive has no `ocp.json` of its own (`name` required in that case, `entry`, `mimes` comma separated, `icon`).

Upstream release archives can be installed straight from the project's GitHub release when it publishes a ready static web build (for example the Craft apps ship `wordcraft-web-<version>.zip` with `index.html` at the root of a single folder). The updater then writes an `ocp.json` into the archive before installing, including the `release` block so the installed app keeps updating from the same repo on its own.

The updater picks the newest published, non-prerelease GitHub release with a matching asset, downloads it, verifies the sha256 digest GitHub reports for the asset, extracts it, validates `ocp.json` (`id` must match the source id, entry must exist), backs up the current directory, swaps the new one in, and writes `.ocp-release` with `release:<tag>`.

- Sources come from `sources.conf` plus the `release` block of installed app manifests; a manifest source wins over a `sources.conf` line with the same id.
- A release archive can wrap files in a top level folder; the updater finds the directory containing `ocp.json`, or for upstream archives the directory containing the entry file.
- Symlinks, absolute paths, `..` paths, and oversized archives are rejected.
- Directories with no stamp or with a `local:` stamp are never replaced unless `--force` is given.
- Backups go to `<backups-dir>/<id>/<timestamp>/`, keeping the newest 5 per app by default.
- Static serving reads the directory on each request, so an updated app is live immediately with no restart.

Commands:

```
ocp update --dry-run
ocp update
ocp update --force drawio
```

`ocp serve` also runs the same update check on an interval (`--update-interval`, default `6h`, `0` disables).

GitHub API requests are unauthenticated unless `OCP_GITHUB_TOKEN` (or `--github-token`) is set. Public release assets need a digest in the API response; releases without one are refused.

## Run

The compose stack expects an existing OpenCloud compose network named `opencloud-test_opencloud-net` and joins the container to it.

```
podman compose -f compose.yml up -d --build --force-recreate
```

The container listens on `ocp:8090` inside that network and publishes no host port. Apps live in `./data/apps`, backups in `./data/backups`.

Add the route to the OpenCloud proxy (`config/opencloud/proxy.yaml` in opencloud-compose, mounted to `/etc/opencloud/proxy.yaml`), then restart OpenCloud:

```yaml
additional_policies:
  - name: default
    routes:
      - endpoint: /ocp/api
        backend: http://ocp:8090
        remote_user_header: X-Remote-User
        skip_x_access_token: true
      - endpoint: /ocp/apps
        backend: http://ocp:8090
        unprotected: true
```

The API route is protected by OpenCloud authentication so only logged-in users can check for and apply updates. Static apps stay unprotected because browsers load their assets without an OIDC bearer header and they expose no user data.

OpenCloud applies its CSP to proxied responses too. Real browser apps such as WordCraft load WebAssembly, so `config/opencloud/csp.yaml` must carry `'''wasm-unsafe-eval'''` under `script-src` (restart OpenCloud after editing) or the browser refuses to compile the wasm module.

Verify:

```
curl -k https://localhost:9200/ocp/api/healthz
curl -k https://localhost:9200/ocp/api/apps
curl -k https://localhost:9200/ocp/apps/hello/
```

To install an app by hand, copy its directory (with `ocp.json`) to `./data/apps/<id>/` and mark it `local:` or leave the stamp out. Write `release:<tag>` only if the updater should manage it.

## OpenCloud web extension

The `web/` directory is an OpenCloud web app that registers OCP tool apps as file handlers, so opening a supported file from OpenCloud Files starts the matching tool inside OpenCloud instead of downloading it. It maps doc/docx/odt/rtf to WordCraft, xls/xlsx/ods/csv/tsv to GridCraft, ppt/pptx/potx/ppsx to DeckCraft and pdf to PDFCraft. The OCP handlers are the default for all mapped formats except pdf; OpenCloud's built-in pdf viewer stays the default for pdf and PDFCraft is only offered as an alternative action.

While active, the extension route hides the OpenCloud top bar and lets the tool fill the viewport. Combined with OpenCloud's `WEB_OPTION_OPEN_FILES_IN_NEW_TAB=true` option, clicking a file opens a dedicated full-screen editor tab.

The extension also adds an OCP application menu entry at `/ocp/manage` that lists installed OCP apps with their versions, installed release and latest available release. It provides Check for updates, per-app Update and Update all actions backed by `/ocp/api/updates/check` and `/ocp/api/updates/apply`.

The extension also adds Files New menu entries for docx, xlsx, pptx, drawio and excalidraw. OpenCloud creates an empty file and the extension immediately writes a bundled blank template, then opens the matching tool. Drawio uses its embed JSON protocol; Excalidraw bridges through its `ocp:excalidraw:scene` localStorage scene and Ctrl+S saves through the host.

The extension embeds the OCP app in an iframe with `?host=parent`, reads the file bytes through the logged-in OpenCloud session and posts them to the app, then writes saves from the app back to the same WebDAV path. New files created by Save As or exports are written in the file's folder.

OpenCloud's proxy config must route only `/ocp/api` and `/ocp/apps` to the OCP backend, not the whole `/ocp` prefix, otherwise the web app route `/ocp/<drive>/<path>` returns 404 from the backend when opened in a new tab or reloaded.

```
pnpm --dir web install
pnpm --dir web build
cp -r web/dist <opencloud-data>/web/assets/apps/ocp
```

Restart OpenCloud after installing or updating the extension so the web service picks up the new manifest. `web/dist` must end up as the directory `web/assets/apps/ocp` containing `manifest.json`.

## Dev

```
go test ./...
go vet ./...
go build -o dist/ocp ./cmd/ocp
./dist/ocp serve --listen 127.0.0.1:8090 --apps-dir ./data/apps --backups-dir ./data/backups --sources ./deploy/sources.conf
```

`VERSION` build arg sets the reported version. Tagging `v*` on GitHub builds linux amd64/arm64 binaries and checksums, builds the OpenCloud web extension zip, and pushes a multi-arch container image to `ghcr.io/sangtd05/ocp:<tag>` (also `:latest`). The image contains only the OCP backend; the OpenCloud web extension is attached to the release as `ocp-web-<tag>.zip` and still needs to be placed in OpenCloud's web apps directory.

```
podman run -d --name ocp --network opencloud-net \
  -e OCP_LISTEN=0.0.0.0:8090 -e OCP_APPS_DIR=/data/apps \
  -v /srv/ocp/data:/data -v /srv/ocp/deploy:/etc/ocp:ro \
  ghcr.io/sangtd05/ocp:v0.3.0
```
