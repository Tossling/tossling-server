<p align="center">
  <img src="docs/images/logo.svg" width="112" height="112" alt="Tossling">
</p>

<h1 align="center">Tossling Server</h1>

<p align="center">
  The server for <a href="https://github.com/tossling/tossling-desktop">Tossling</a>: one clipboard for your computers and phones.<br>
  One Docker container that relays ciphertext and never sees the clipboard.
</p>

<p align="center">
  <a href="https://github.com/tossling/tossling-server/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/tossling/tossling-server?color=3067B8"></a>
  <a href="https://github.com/tossling/tossling-server/pkgs/container/tossling-server"><img alt="Docker image on GHCR" src="https://img.shields.io/badge/docker-ghcr.io-3067B8"></a>
  <a href="LICENSE"><img alt="License: GPL-3.0" src="https://img.shields.io/badge/license-GPL--3.0-3067B8"></a>
</p>

<p align="center">
  <img src="docs/images/server-setup.png" width="420" alt="The setup page after the first start">
  &nbsp;
  <img src="docs/images/server-project.png" width="420" alt="A project in the web panel with its events">
</p>

It relays encrypted messages between the devices of a room and keeps attachments for three hours.

Tossling Server is [ntfy](https://github.com/binwiederhier/ntfy) inside, unmodified and embedded as a Go
library, with a Tossling layer in front: a single binary that sets itself up on the first start, its own
web page, and the access rules Tossling needs. Tossling apps and anything that publishes to ntfy keep working.
What the apps send to each other, with test vectors for a new client, is in [docs/PROTOCOL.md](docs/PROTOCOL.md).

Status: early, in daily use by the author. Expect changes before 1.0.

## Docker

Save this as `docker-compose.yml`, set `TOSSLING_BASE_URL` to the address the devices will use, and start it:

```yaml
services:
  tossling-server:
    image: ghcr.io/tossling/tossling-server:latest
    restart: unless-stopped
    ports:
      - "8090:8090"
    environment:
      TOSSLING_BASE_URL: https://tossling.example.com
    volumes:
      - ./data:/data
```

```bash
docker compose up -d
docker compose logs tossling-server
```

The image is built for linux/amd64 and linux/arm64. To build it yourself instead, clone the repository and run
`docker build -t tossling-server .`.

The log of the first start shows a link to the setup page: it checks the address, shows the command
for the Mac and the token, and stops working once you press Done or after 24 hours. A new link:
`docker compose exec tossling-server tossling-server setup-link`. Data lives in `./data`. The server runs as user
10001 and makes `./data` its own when it starts (`TOSSLING_RUN_AS` sets another `uid:gid`).
Put the server behind HTTPS (a reverse proxy such as Caddy or Nginx Proxy Manager) and add
`TOSSLING_BEHIND_PROXY: "true"`; the proxy must accept request bodies up to 600 MB for large files.

## Projects

A project is a channel that services publish events to and every Tossling device shows in Notifications.

```bash
tossling-server project add backend-alerts "Backend"   # in Docker: docker compose exec tossling-server tossling-server project add …
tossling-server project list
tossling-server project remove backend-alerts
```

`add` creates the channel, makes it appear on all devices and prints a token that can only publish to that
channel, with a `curl` example. A service that feeds several channels keeps one token:
`tossling-server project add axrock AxRock --publisher backend` lets the publisher `backend` (created by its
first project) write to one more channel. The devices can read every channel on the server but write only to their
rooms, `mac` and `claude`.

A gadget that only shows notifications, such as a desk display, gets a reader instead of a device token:

```bash
tossling-server reader add screen monitoring backend-alerts
tossling-server reader list
tossling-server reader remove screen
```

`add` prints a token that can only read the listed channels: it cannot publish, manage projects or see rooms and other
channels. `list` shows what each reader can read and when it was last used, `remove` cuts its token off.

## Web panel

<p align="center">
  <img src="docs/images/server-overview.png" width="600" alt="The overview page of the web panel">
</p>

`/admin` manages the server in the browser: an overview (rooms in use, project events, storage, Firebase), projects with
their recent events (create, rename, send a test event, new publisher token, delete) and security (room tokens and
publishers with when their tokens were last used, a new setup link, the panel password, signing out everywhere). The page with a new publisher token also gives
webhook addresses for GitHub, Grafana and Alertmanager: they carry the token in the address, and ntfy's templates turn
their JSON into a title and a message. The password is set on the
setup page or with `tossling-server admin-password`. Sessions last 30 days; sign-in attempts are limited per address.

The same project operations are open to the Tossling apps with the device token: `GET /v1/tossling/projects`,
`POST /v1/tossling/projects` (`{"topic": "…", "name": "…", "publisher": "…"}`, answers with the publisher token once) and
`DELETE /v1/tossling/projects/<channel>`.

## Instant delivery to phones

The Android and iPhone apps wake up through Firebase Cloud Messaging, which reaches an iPhone through Apple's push
service. Set `TOSSLING_FIREBASE_KEY_FILE` to the service account JSON of the Firebase project the apps are built with
(mount it into the container, readable by user 10001). Without it new items reach the phone when the app opens. The
Android app can keep a connection of its own instead (its "Keep a connection" setting): `/v1/tossling/health` reports
`"push": false`, and the app turns that on by itself.

The health answer also carries `url`, the address from `-base-url`. Apps that reach the server under another
name (an old domain) check that the new address answers with the same token and move there by themselves, so a
server can change its domain: point both names at it, set the new `-base-url`, and drop the old name later.

## Build and run

Go and a C compiler (for SQLite) are needed.

```bash
make build
./build/tossling-server -base-url https://tossling.example.com -data /var/lib/tossling-server
```

On the first start the server creates the device user (`tossy`, the name devices have always used), its access rules and a token, and prints a link
to the setup page; `tossling-server setup-link` prints a new one. `-listen` sets the address (default `:8090`); `-behind-proxy` takes the client
address from `X-Forwarded-For` when a reverse proxy stands in front; `-trusted-proxies` (addresses or networks, comma-separated)
believes that header only from the proxy, so a client that reaches the port directly cannot pick its own address. Every flag can also come from the
environment: `TOSSLING_BASE_URL`, `TOSSLING_DATA`, `TOSSLING_LISTEN`, `TOSSLING_BEHIND_PROXY=true`, `TOSSLING_TRUSTED_PROXIES`, `TOSSLING_FIREBASE_KEY_FILE`, `TOSSLING_DEMO=true`,
`TOSSLING_RUN_AS` (Linux, when started as root).
`-demo` is for a public demo server, see [demo/](demo/README.md).
Only one server may use a data directory at a time.

`make smoke` builds the server, starts it on a free port with empty data and checks the protocol
Tossling relies on.

`make build` copies the ntfy sources of the version in `go.mod` into `third_party/ntfy` and adds the two
placeholder files ntfy expects instead of its web app and docs; nothing else is changed.

## Upgrading from Tossy Server

The project was called Tossy before 0.2. A server from that time upgrades in place: `TOSSY_*` variables are still read,
the settings stay in `tossy-server.json`, and paired devices keep working. Since 0.3 the API lives at `/v1/tossling/…` and
new rooms use `tossling-*` channels; the old `/v1/tossy/…` path and `tossy-*` channels keep working for devices that
still use them.

## Reporting a vulnerability

See [SECURITY.md](SECURITY.md).

## License

GPL-3.0, see LICENSE and NOTICE.
