# Tossling protocol

This is what a Tossling app has to do to share a clipboard with the other apps: the macOS app
([tossling-desktop](https://github.com/tossling/tossling-desktop)), the Android app
([tossling-mobile-releases](https://github.com/Tossling/tossling-mobile-releases)) and anything written later. The
[test vectors](vectors.json) pin down every byte that is derived or encrypted; a new client should pass all of them.

Tossling Server is [ntfy](https://ntfy.sh) with a small API next to it, so most of the transport is plain ntfy:
publishing to a topic, subscribing to `/<topic>/json`, attachments. Everything a room carries is encrypted on the
devices; the server sees topic names, sizes and times, never the content.

Some names still say `tossy`: the protocol was born as Tossy, and the labels that go into hashes and key derivation
keep that name forever (changing them would break every existing room).

## Contents

- [Server](#server)
- [Rooms](#rooms)
- [Messages](#messages)
- [Files](#files)
- [Devices in a room](#devices-in-a-room)
- [Joining](#joining)
- [Removing a device](#removing-a-device)
- [Projects](#projects)
- [Moving the server](#moving-the-server)
- [Compatibility](#compatibility)

## Server

Every request carries the device token: `Authorization: Bearer <token>`. The token belongs to the server's device
user (`tossy`), which can read and write `tossling-*`, `tossy-*`, `mac` and `claude`, and read every other topic.
Anyone, without a token, can read `tossling-inv-*` and `tossy-inv-*` (invites, below), and download an attachment by
its URL.

### Health

`GET /v1/tossling/health` (no token):

```json
{"server": "tossling-server", "version": "0.3.2", "push": true, "url": "https://tossling.example.com"}
```

- `server` is `tossling-server`. Servers before 0.3 answered only on `/v1/tossy/health` with `tossy-server`.
- `push`: the server can wake Android through Firebase. Without it the phone keeps a connection of its own.
- `url`: the server's main address, see [Moving the server](#moving-the-server).
- `devices`: the server gives every device a [token of its own](#device-tokens).

A client checks the server with `GET /v1/account` and the token: 200 means the token works, 401/403 that it does not.

### Tossling API

The API lives under `/v1/tossling`; `/v1/tossy` is the same API under its old name. A client that gets 404 with a
body that is not a JSON error from `/v1/tossling/…` retries under `/v1/tossy/…` (a server before 0.3).

| Request | Answer |
|---|---|
| `GET /v1/tossling/projects` | `[{"topic", "name", "publisher"}]` |
| `POST /v1/tossling/projects` with `{"topic", "name", "publisher"?}` | 201, `{"topic", "name", "publisher", "token"?, "example"?}`: the publisher token comes only when the publisher is new |
| `DELETE /v1/tossling/projects/<topic>` | 200 |
| `POST /v1/tossling/devices` with `{"id", "name"}` | `{"token"}`, a [token of the device's own](#device-tokens) |
| `DELETE /v1/tossling/devices/<id>` | `{"removed": n}` |

### ntfy, as the apps use it

| What | Request |
|---|---|
| Publish a short message | `POST /<topic>`, body is the message |
| Publish with an attachment | `PUT /<topic>`, body is the attachment, `X-Message: <message>`, `X-Filename: clip.bin` |
| Listen | `GET /<topic>[,<topic>…]/json?since=<id or duration>`: one JSON event per line, keep-alive events in between |
| Fetch what was missed | `GET /<topic>/json?poll=1&since=<id or duration>` |
| Download an attachment | `GET <attachment.url>`, with the token only when the URL has the scheme, host and port of the room's server |
| Subscriptions (projects) | `GET /v1/account` → `subscriptions: [{"base_url", "topic", "display_name"}]` |
| New token | `POST /v1/account/token` with `{"label": "tossling", "expires": 0}` → `{"token"}` |
| Retire a token | `DELETE /v1/account/token` with `X-Token: <old token>` |

The apps send `X-Priority: 4`. Only `"event": "message"` events matter; everything else is skipped. Attachments up to
520 MiB are kept for 3 hours. ntfy keeps a body of up to 4,096 bytes as the message and turns a longer one into an
attachment.

The attachment URL comes with the event, outside the envelope, and anyone who can publish to the topic can point it
anywhere (`X-Attach`). So the token goes only to the room's own server, and a refusal from another host does not
count against the server (below).

A room token must not expire, so devices always send `"expires": 0`. Plain ntfy gives a token without `expires` 72
hours, and nothing extends it. Tossling Server 0.4.0 and later issue room tokens without an expiry even when a device
leaves `expires` out, and at the first start make the room tokens left from older versions permanent. ntfy keeps at
most 60 tokens per user and drops the extra ones by expiry, which would hit a live room, so Tossling Server answers
409 instead of issuing a 61st token. The owner removes unused room tokens in the server panel.

When the server refuses the token (401 on a topic, 401 or 403 on `/v1/account`), the device stops and says that its
token is no longer accepted and it has to be connected again. It retries after 1, 2, 4 … minutes, at most every 30
minutes, and starts over when it gets a new room, token or server. ntfy counts failed sign-ins per address and, after
30 of them, answers 429 to every request from that address, including the devices behind the same router that still
have a good token. A 429 gets the same pauses and is shown as a connection problem.

Tossling Server 0.5.1 and later remember for an hour a token that ntfy refused and that the server's own token list
confirms as unknown, and answer 401 to it without passing it to ntfy. A device that keeps knocking with one dead token
then costs ntfy's counter one attempt an hour instead of one a minute, and the rest of the network keeps working. A
token the server has not seen yet still goes to ntfy and counts, so guessing tokens stays limited.

## Rooms

A room is one ntfy topic plus a 32-byte AES key. Every device of the room publishes to the topic and listens to it.

- **Topic**: a prefix and 24 lowercase hex characters (12 random bytes), for example
  `tossling-0123456789abcdef01234567`. The prefix is `tossling-` when the server's health answers with
  `tossling-server`, otherwise `tossy-`. Both prefixes are rooms for every client.
- **Key**: 32 random bytes, sent around as standard Base64 with padding.
- **Device id**: 16 lowercase hex characters, chosen once per device and kept across rooms. The Mac picks 8 random
  bytes. Android uses the first 16 hex characters of `SHA-256("tossy-device:" + ANDROID_ID)`, so a reinstall keeps
  the id (vectors: `device`).
- **Identity**: an X25519 key pair per device. The public key goes into `hello` as `pk` and lets the room send the
  device a new key when another device is removed.
- **Owner**: the device id of whoever created the room. The owner cannot be removed from the room.

## Messages

Every message in a room is an **envelope**: a JSON object (the meta) encrypted with the room key.

```
envelope = Base64( nonce[12] || AES-256-GCM(room key, nonce, meta JSON) || tag[16] )
```

No associated data, a fresh random nonce for every message (vectors: `envelope`). The envelope is the ntfy message.
Content that does not fit in the meta (images, long text, old-style files) travels as the ntfy attachment, encrypted
the same way with the same key: `nonce || ciphertext || tag`, raw bytes, not Base64.

### Meta

| Key | Meaning |
|---|---|
| `k` | Kind: `text`, `image`, `file`, `hello`, `ping`, `bye`, `rekey`, `kick`, `move` |
| `m` | MIME type of the content, `text/plain` for control messages |
| `src` | The sender's platform: `mac`, `android` (see [Compatibility](#compatibility)) |
| `n` | The sender's device name |
| `id` | The sender's device id |
| `to` | Optional list of device ids: only they act on the message |
| `v` | Text content, when it is inline |
| `f` | File name |
| `x` | File format: `2` is the streamed format below; absent means the whole file is one encrypted attachment |
| `s` | File size before encryption, bytes |
| `pk` | The sender's X25519 public key, Base64 (on control messages) |
| `re` | `true` on the `hello` of a device that has just joined: its `pk` replaces the one the others knew |
| `inv` | On a `hello`: the invite topic it answers |
| `e`, `keys`, `r`, `key` | Fields of `rekey` and `move`, below |
| `ts` | When the sender sealed the message: Unix time in milliseconds |
| `mid` | The message's own id: 16 lowercase hex characters (8 random bytes), new for every message |
| `sens` | `true` on text or an image the sender's system marks as secret, such as a password manager's copy |

Readers ignore keys they do not know.

### Content

- **Text**: `k=text`, `m=text/plain`. Up to 2,400 bytes of UTF-8 go inline as `v` with `POST`, if the envelope with
  them fits in ntfy's 4,096-byte message (escaping and Base64 can take 2,400 bytes past it); otherwise the text is the
  attachment. The Mac sends at most 1 MB of text.
- **Image**: `k=image` with its MIME type (`image/png`, `image/jpeg`, …), always an attachment. The Mac sends up to
  15 MB and scales bigger images down.
- **File**: `k=file`, `f`, `x=2`, `s`, streamed (next section). Files are sent only when the user asks; up to 500 MB.
  A folder goes as a `.zip`.
- **Secret content** (`sens: true`): the receiver puts it on the clipboard marked so that clipboard history, cloud
  clipboards and previews leave it out (Android `ClipDescription.EXTRA_IS_SENSITIVE`; iOS `localOnly` with an
  expiration date; macOS `org.nspasteboard.ConcealedType`; Windows `CanIncludeInClipboardHistory = 0` and
  `CanUploadToCloudClipboard = 0`; Linux `x-kde-passwordManagerHint: secret`), does not keep it in its own history and
  does not show it in notifications. Apps do not send such content by themselves: only when the user sends it on
  purpose, and then with `sens`.

### Receiving

1. Open the envelope; a message that does not open is skipped (another room key).
2. Skip it if `id` is this device's id, or if `to` is present and does not include this device.
3. Control kinds are handled as described below.
4. Skip it if its `mid` is among those this device handled in the last 3 hours: the server, or anyone with a token,
   can publish an old envelope again.
5. Content older than 15 minutes is not put on the clipboard (Android still lists it in its history). The age is the
   larger of now minus the event's `time` and now minus `ts`, so a replayed envelope stays old; `ts` more than 5
   minutes in the future counts as old too. A message without `ts` (an older sender) goes by the event's `time` alone.
   A file is still fetched for up to 3 hours, then it is gone from the server.
6. Echo protection: a device that has just put something on the clipboard, or just sent it, ignores the same content
   (by SHA-256) coming back within 60 seconds, and does not send what it has just received.

A client remembers the id of the last event it handled and asks for `since=<id>` after a reconnect; the first time it
asks for `since=15m` (the Mac uses `900s`). Since ntfy 2.31 (Tossling Server after 0.5.2), `since=<id>` also returns the other
messages of that id's second, so a client keeps the ids of the latest events it handled and skips them.

## Files

Files use a chunked stream, so neither side holds the whole file in memory (vectors: `tsy2`).

```
header = "TSY2" || chunk size (uint32, big endian) || prefix[7] || 0x00          16 bytes
chunk i = AES-256-GCM(room key, nonce_i, plaintext_i, aad = header) || tag[16]
nonce_i = prefix[7] || i (uint32, big endian) || last (0x01 for the last chunk, else 0x00)
```

- The chunk size is 1 MiB when sending; a reader accepts anything from 1 byte to 16 MiB.
- The plaintext is cut into chunks of exactly the chunk size; the last chunk holds the rest and can be empty (a file
  whose size is a multiple of the chunk size ends with an empty last chunk).
- A reader reads `chunk size + 16` bytes at a time; a shorter read is the last chunk.
- Sealed size: `16 + size + 16 × (size / chunk size + 1)`, so the upload can carry `Content-Length`.
- Received files go to the user's Downloads. Desktops put them into a `Tossling` folder there and onto the clipboard
  as a file, ready to paste.

## Devices in a room

There is no member list on the server: every device builds its own from the messages it sees.

- Any message adds or refreshes its sender: `id`, `n`, `src`, `pk`, and the event time as "last seen". A device seen
  within 5 minutes counts as online.
- A stored `pk` changes only through a fresh `hello` with `re: true` (its `ts` within 15 minutes). Any member can
  send one in another device's name, so the change is never silent: the device keeps the first key it saw for that
  member and, when a `re` hello brings a different one, takes it but marks the member "key changed" with the time.
  Devices shows the mark until the user accepts the key there, and removing a device warns, naming every remaining
  device whose key changed, before anything is sent (see [Removing a device](#removing-a-device)).
- **hello**: "I am here", with `pk`. Sent when a device joins (`re: true`), changes its name, or answers a ping
  (`to: [the pinging device]`).
- **ping**: asks everyone to answer with a `hello`. The Mac sends `ping` on start when it does not know anyone yet,
  `hello` otherwise; Android pings at most once a minute, when its home or devices screen opens.
- **bye**: the sender leaves; the others forget it.
- Old devices without an `id` are known as `legacy-<src>-<name>`.

## Joining

### Phone: QR code

A desktop shows its room as a QR code. The payload is JSON with sorted keys:

```json
{"id": "a1b2c3d4e5f60718", "k": "<room key>", "n": "Studio", "o": "<owner id>", "pk": "<public key>",
 "r": "tossling-0123456789abcdef01234567", "s": "https://tossling.example.com", "t": "<token>", "v": 2}
```

`v=1` codes (before rooms) carry `in` and `out` topics instead of `r`; they are legacy. The phone checks the room
(`poll` with the token), saves it, adds the desktop from `id`, `n` and `pk`, and sends `hello` with `re: true`.

### Desktop: invite code

A device already in the room invites another one with a one-time code, without the server storing anything.

- The code is 10 characters from `0123456789ABCDEFGHJKMNPQRSTVWXYZ` (50 bits), shown as `7KQ2M-9XDRT`. Before use it
  is normalized: upper case, letters and digits only.
- Seed: `PBKDF2-HMAC-SHA256(password = code, salt = "tossling-invite-v2", 600,000 iterations, 32 bytes)`.
- Key: `HKDF-SHA256(ikm = seed, salt = empty, info = "tossling-invite-key", 32 bytes)`.
- Topic: the room prefix, `inv-`, and `HKDF-SHA256(ikm = seed, salt = empty, info = "tossling-invite-topic", 12 bytes)`
  in hex (vectors: `invite_v2`). The topic comes from the stretched seed, so whoever sees the topic name (the server,
  a proxy's log) cannot find the code faster than by running PBKDF2 for every guess.
- Codes of 8 characters are version 1, made by older apps: topic = the first 12 bytes of
  `SHA-256("tossy-invite-topic:" + code)` in hex, key = `PBKDF2-HMAC-SHA256(code, "tossy-invite-v1", 300,000, 32)`
  (vectors: `invite`). The topic of a version 1 code gives the code away in minutes, so apps only join with them and
  never make them. The joiner picks the version by the code's length.
- The invite is the JSON `{"s", "t", "r", "k", "n", "exp", "o"?}` (server, token, room, room key, inviter's name,
  expiry in Unix seconds, owner) sealed with that key like an envelope (vectors: `invite`).
- The inviter publishes it with `X-Cache: no`, so ntfy delivers it only to whoever is listening right now, and
  repeats every 15 seconds for up to 10 minutes. It expires 10 minutes after it was made.
- The joiner listens on `tossling-inv-…` and `tossy-inv-…` at once (it cannot know which prefix the inviter's room
  uses), without a token, opens the first invite that decrypts, checks `exp`, saves the room and publishes a `hello`
  to it with `re: true`, its `id`, and `inv` set to the topic the invite came from. The inviter stops when it sees
  that `hello`.

## Device tokens

On a server whose health says `"devices": true` (Tossling Server 0.5.0 and later, except demo servers) every device
talks to the server with a token of its own. The room still has its shared token, but devices use it only to invite
others and to get their own token. A dead shared token then stops new devices from joining and cuts off nobody, and a
removed device loses its own token at once.

- **Getting one**: `POST /v1/tossling/devices` with `{"id": "<device id>", "name": "<device name>"}`, authorized by
  any token the server accepts, answers `{"token"}`. The server labels it `tossling-device:<id>:<name>` and keeps one
  token per device id: an older one with the same id is deleted. 409 when the server already keeps 60 tokens.
- A device that has only the shared token (it has just joined, set the room up, or comes from an older version) asks
  for its own token as soon as it can, keeps the shared one aside and talks with its own from then on.
- QR codes and invite codes carry the shared token, as before.
- **Removing**: `DELETE /v1/tossling/devices/<id>` deletes every token of that device and answers `{"removed": n}`.
- Devices of older versions keep living on the shared token, so a room can mix both.

## Removing a device

Any device can remove another one except the owner. Removal moves everyone else to a new room the removed device
does not know:

Before anything is sent, the removing device checks the remaining devices (every member except itself and the
removed one):

- If one has no `pk`, the removal is refused and names it: that device has to be opened (it then says `hello` with its
  key) or updated first. Otherwise the new key would have to go under the old room key, which the removed device knows.
- If one is marked "key changed" (see [Devices in a room](#devices-in-a-room)), the user is warned and names it, and
  goes on only after confirming.

Then:

1. Make a new room topic and key, and issue a new shared token (`POST /v1/account/token`). If the removal stops before
   the `rekey` is published, delete that token again.
2. Publish `kick` with `to: [removed id]`. That device forgets the room (the owner ignores a kick).
3. Publish `rekey` with `to` = the remaining ids, `e` = an ephemeral X25519 public key and `keys` = for each
   remaining id, the secret `{"key", "r", "t"?}` (JSON, sorted keys) sealed for that device (vectors: `rekey`):

   ```
   shared = X25519(ephemeral private, recipient public)
   KEK    = HKDF-SHA256(ikm = shared, salt = ephemeral public || recipient public, info = "tossy-rekey-v1", 32 bytes)
   box    = Base64( nonce[12] || AES-256-GCM(KEK, nonce, secret, aad = recipient id) || tag[16] )
   ```

   Apps before this rule put `r` and `key` in the clear inside the envelope (still under the old room key) when a
   remaining device had no `pk`, and issued no new token; a receiver still accepts such a `rekey`.
4. Everyone, the sender included, switches to the new room and shared token, forgets members not in `to` plus the
   sender, and says `hello` there. A device with a [token of its own](#device-tokens) keeps talking with it and only
   puts the new shared token aside. On a server with device tokens the sender then deletes the removed device's own
   tokens (`DELETE /v1/tossling/devices/<id>`), after `kick` and `rekey` are out, so a device that is online still
   hears the kick. The old token is deleted a day later (`DELETE /v1/account/token`). A 404 means it is
   already gone. A 409 means it is the server's own token from the setup page, which cannot be deleted: a removed
   device that had it can still reach the server, but no longer knows the room key.

**move** (`r`): sent by a desktop on the old pre-room phone channel to tell a phone that predates rooms where the room
is. Only legacy pairings act on it.

## Projects

Projects are ntfy topics that services publish to and every device shows as notifications. They are not rooms and not
encrypted: they are ordinary ntfy messages (`title`, `message`, `priority`, `click`, `tags`, `icon`, Markdown when
`content_type` is `text/markdown`).

- The list is the device user's ntfy subscriptions: `GET /v1/account`, every topic that is not a room, named by
  `display_name`. The server keeps them under its current `base_url`.
- A device listens to the topics the user has not muted (muting is local). The Mac mutes `mac` and `claude` by default.
- Devices create and delete projects through the [Tossling API](#tossling-api).

## Moving the server

When `health.url` names another address than the one a device uses, the device:

1. accepts it only if it is `https`, or has the same scheme as now;
2. checks that `<url>/v1/tossling/health` is a Tossling server and that `<url>/v1/account` accepts the token;
3. switches to it and keeps everything else (rooms, keys, ids).

If a check fails it stays where it is and tries again later (the Mac every 6 hours).

## Android push

With Firebase set up (`push: true`), ntfy wakes the phone through a Firebase topic named after the room. The push
carries no content: the phone then fetches the room with `poll=1`.

## Compatibility

- Unknown meta keys, unknown kinds and unknown events are ignored.
- Both topic prefixes are rooms; both invite topics are listened to; both API prefixes are tried.
- Labels inside hashes and key derivation stay as they are: `tossy-device:`, `tossy-invite-topic:`,
  `tossy-invite-v1`, `tossy-rekey-v1`, `tossling-invite-v2`, `tossling-invite-key`, `tossling-invite-topic`.
- `ts`, `mid` and `sens`, version 2 invites and the removal checks came in November 2026. Older apps ignore the new
  keys, messages from older apps come without them, and an older app cannot join with a 10-character invite code.
- `src`: `mac`, `windows` and `linux` are computers; `android`, `ios` and any value an app does not know are phones.
  Apps before 0.4 treat only `mac` as a computer and show the others as phones.
