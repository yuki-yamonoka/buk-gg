# Minecraft whitelist via Microsoft account linking

Status: draft on branch `feature/minecraft-whitelist`. Nothing here is deployed.

## Goal

A BUK member logs in on buk.gg with BCC login (as today), clicks "Link Microsoft account",
signs in with Microsoft, and is then whitelisted on the BUK Minecraft network for both
Java Edition and Bedrock Edition. The BungeeCord proxy on Fate enforces the whitelist
at login, by UUID, and keeps working from a local cache if the buk.gg backend is down.

## Current setup on Fate (read-only look, 2026-12-13)

- Proxy: BungeeCord build 2111 (upstream md_5 BungeeCord, not Waterfall), Java 22,
  `online_mode: true`, `ip_forward: true`, listener `0.0.0.0:25565`, LuckPerms-Bungee 5.5.57.
- Backends behind the proxy (lobby, survival-26.3, brunstad, ...) run `online-mode=false`
  with `bungeecord: true`. Only `lobby` has its own vanilla whitelist on
  (`white-list=true`, `enforce-whitelist=true`, 646 entries).
- No Geyser or Floodgate on the proxy. Geyser-Spigot + Floodgate exist only on `jentelan`,
  a standalone server (not behind the proxy) with Floodgate `username-prefix: "."` and
  `replace-spaces: true`.
- So today Bedrock players cannot reach the proxied network at all. Bedrock support at the
  proxy needs Geyser-BungeeCord + Floodgate-BungeeCord installed on the proxy (and UDP 19132
  open). That is a separate go-live step that David decides.

## Account linking flow

1. Web (`/minecraft`): the logged-in user clicks "Link Microsoft account". The browser
   creates a random `state` and a PKCE `code_verifier`, stores both in `sessionStorage`,
   and redirects to
   `https://login.microsoftonline.com/consumers/oauth2/v2.0/authorize`
   with `client_id`, `response_type=code`, `redirect_uri=<origin>/minecraft`,
   `scope=XboxLive.signin`, `state`, `code_challenge` (S256), `prompt=select_account`.
2. Microsoft redirects back to `/minecraft?code=...&state=...`. The page checks `state`,
   then POSTs `{code, codeVerifier, redirectUri}` to `POST /minecraft/link` with the BCC
   bearer token.
3. Backend (`backend/microsoft`):
   - exchanges the code at `https://login.microsoftonline.com/consumers/oauth2/v2.0/token`
     (client id + client secret + PKCE verifier; redirect URI must be on an allowlist),
   - Xbox Live user token: `POST https://user.auth.xboxlive.com/user/authenticate`
     (`RpsTicket: d=<access token>`),
   - XSTS for `http://xboxlive.com` gives the **XUID** (`xid`) and **gamertag** (`gtg`),
   - XSTS for `rp://api.minecraftservices.com/` then
     `POST https://api.minecraftservices.com/authentication/login_with_xbox` and
     `GET https://api.minecraftservices.com/minecraft/profile` give the **Java UUID and name**.
     A 404 means the account has no Java profile (Bedrock only, or Game Pass user who has
     never started the Java launcher); the link still succeeds for Bedrock.
   - The Microsoft, Xbox and Minecraft tokens are used once and dropped. Nothing but the
     identifiers below is stored. No refresh token is requested (`offline_access` is not in the scope).
4. The backend stores the link and returns the updated settings. The user can unlink.

XSTS errors are mapped to readable messages (no Xbox profile yet, child account that needs
to be added to a Microsoft family, country not supported, banned).

## UUIDs: Java vs Bedrock

- **Java**: the Mojang profile UUID from `minecraft/profile` (online-mode UUID). The proxy
  runs `online_mode: true`, so `PendingConnection.getUniqueId()` at login is exactly this UUID.
- **Bedrock via Floodgate**: Floodgate gives Bedrock players the UUID
  `new UUID(0, xuid)`, i.e. `00000000-0000-0000-000X-XXXXXXXXXXXX` with the XUID as the
  low 64 bits, and the name `<prefix><gamertag>` (prefix `.`, spaces to `_`, cut to 16 chars).
  The backend stores the XUID and computes the Floodgate UUID; the name is only for display.
- **Floodgate account linking** (a Bedrock player linked to a Java account through
  Floodgate's global linking) makes the player appear with their Java UUID. That case is
  covered by the Java entry.
- The plugin checks UUIDs only. Names are display data and can change.

## Data model (Firestore)

- `settings/<personId>` (existing doc) gets `minecraft: [MinecraftLink]`, max 2 per person,
  as for Discord. `MinecraftLink = {xuid, gamertag, javaUuid?, javaName?, floodgateUuid, linkedAt, updatedAt}`.
- `minecraftLinks/<xuid>` (new, index) = `{personId, ...same fields}`. It guarantees that one
  Microsoft account can be linked to only one BCC person, and it is what the proxy endpoint
  reads (one collection scan, no scan of all settings). Both docs are written in one
  Firestore transaction.

## Proxy endpoint

`GET /proxy/whitelist`, header `X-Proxy-Key: <secret>` (constant-time compare against env
`PROXY_API_KEY`; the endpoint is disabled if the env var is empty). Response:

```json
{"version": "<sha256 of entries>", "generatedAt": "...",
 "entries": [{"uuid": "...", "name": "Steve", "platform": "java"},
             {"uuid": "00000000-0000-0000-0009-...", "name": ".Gamer_Tag", "platform": "bedrock"}]}
```

No personId, email or BCC data goes to the proxy. `ETag`/`If-None-Match` are supported, so
polling every 60 s is cheap (304 when nothing changed).

## BungeeCord plugin (`bungee-whitelist/`)

- Java 17 target, Maven, depends only on `bungeecord-api` (provided). Gson comes with Bungee.
- `LoginEvent`: allowed if the UUID is in (backend list ∪ manual list ∪ bypass list).
  Otherwise the login is cancelled with a configurable kick message that tells Java and
  Bedrock players where to link (`https://buk.gg/minecraft`).
- `enforce: false` by default: it then only logs who would have been kicked. Going live is a
  config switch after checking the log.
- Backend list is fetched async every `refresh-seconds` and written atomically to
  `plugins/BukWhitelist/cache.json`. On start the cache is loaded first. If the backend is
  down the last good list stays in use. A successful fetch with an empty list while the cache
  is non-empty is refused unless `allow-empty-remote: true` (guards against a broken backend
  wiping everyone).
- Bypass for ops: `bypass` UUID list in config, managed by command. (Bungee has no
  per-UUID permission at `LoginEvent` time, so the bypass is by UUID, not by permission.)
- Commands (`/bukwl`, permission `bukwhitelist.admin`, console always allowed):
  `status`, `reload`, `refresh`, `add <name|uuid>`, `addbedrock <gamertag>`,
  `remove <name|uuid>`, `bypass add|remove <name|uuid>`, `list`, `import <whitelist.json>`.
  Java names resolve through the Mojang API, Bedrock gamertags through the GeyserMC global
  API (`api.geysermc.org/v2/xbox/xuid/<gamertag>`). Lookups run async.
- `import` reads a vanilla `whitelist.json` (e.g. lobby's 646 entries) into the manual list,
  so moving from the lobby whitelist to the proxy loses nobody.

## Security

- No secrets in the repo. Backend env: `MICROSOFT_CLIENT_ID`, `MICROSOFT_CLIENT_SECRET`,
  `MICROSOFT_REDIRECT_URIS` (comma separated allowlist), `PROXY_API_KEY`. Web env:
  `VITE_MICROSOFT_CLIENT_ID` (public). Plugin: `api-key` in its config on the server, or
  env `BUKWL_API_KEY`. Real values belong in 1Password / the Cloud Run secret store.
- OAuth: `state` (CSRF) and PKCE; the backend only accepts redirect URIs on the allowlist.
- Link endpoint is behind BCC login and rate limited per person (default 5 per 10 min);
  the proxy endpoint is rate limited per client IP (default 30 per minute) and needs the key.
- The global auth middleware rejects any invalid `Authorization: Bearer` header, so the proxy
  key uses its own header (`X-Proxy-Key`).
- Stored data is minimal: XUID, gamertag, Java UUID and name, timestamps.

## Open questions for David

1. Who may be whitelisted: every BCC login, or only `hasMembership == true`? The existing
   code reads the flag but never uses it. The draft has `MINECRAFT_REQUIRE_MEMBERSHIP`
   (default `true`).
2. Azure app: Fredrik's/BUK's tenant or Skoland's? It needs Mojang approval for the
   Minecraft API (form at https://aka.ms/mce-reviewappid), which can take a while. Until it
   is approved the Java lookup fails with 403, and only Bedrock linking works.
3. Bedrock on the proxy: install Geyser-BungeeCord + Floodgate on the proxy and open UDP 19132?
4. Rollout: keep lobby's own whitelist, or turn it off once the proxy whitelist is enforced
   (after importing its 646 entries)? With both on, newly linked players are still stopped
   at the lobby.
5. Does Fredrik want this upstream? Then it goes as a PR to fredrikvedvik/buk-gg after David's OK.
6. Admin view on buk.gg for links (search, remove), or are the proxy commands enough for now?

## What has to be created before it can run (not done; needs David)

Azure app registration (Microsoft Entra admin center, App registrations, New registration):

- Name: e.g. "BUK Minecraft link".
- Supported account types: **Personal Microsoft accounts only** (the `consumers` tenant,
  which `XboxLive.signin` requires).
- Redirect URI, platform **Web**: `https://<buk.gg web origin>/minecraft`, plus
  `http://localhost:5173/minecraft` for local development if wanted.
- Certificates & secrets: one client secret. Store it in 1Password, then put it in the backend's secret store.
- Then submit the app id to Mojang at https://aka.ms/mce-reviewappid, so `login_with_xbox` works.
  Without that step only Bedrock is linked.

Config values (placeholders only in the repo):

| where | name | value |
| --- | --- | --- |
| backend env | `MICROSOFT_CLIENT_ID` | Application (client) ID |
| backend env (secret) | `MICROSOFT_CLIENT_SECRET` | client secret value |
| backend env | `MICROSOFT_REDIRECT_URIS` | comma list, exactly as registered |
| backend env (secret) | `PROXY_API_KEY` | long random string, e.g. `openssl rand -base64 48` |
| backend env | `MINECRAFT_REQUIRE_MEMBERSHIP` | `true` (default) or `false` |
| backend env | `FLOODGATE_PREFIX`, `FLOODGATE_REPLACE_SPACES` | `.` and `true` (as on jentelan) |
| web `.env` | `VITE_MICROSOFT_CLIENT_ID` | same Application (client) ID (public) |
| proxy env | `BUKWL_API_KEY` | same as `PROXY_API_KEY` |

None of this costs money. An Azure account for app registrations is free.

## Tested so far (locally, nothing deployed)

- Backend unit tests cover these cases:
  - the Microsoft → Xbox → XSTS → Minecraft chain against a fake server: a full account, a Bedrock-only account, an app Mojang hasn't approved yet, and the XSTS error codes;
  - the redirect allowlist;
  - Floodgate UUID and name;
  - link rules: one Microsoft account per person, max 2 per person, relink, and unlink;
  - the proxy endpoint: the key, the ETag, no personId leak, and rate limits.
- The Firestore transaction code compiles but has only been run through the in-memory store.
  It still needs one run against a Firestore emulator or a test project.
- Plugin unit tests cover the decision order, cache and lists files, a vanilla whitelist.json import, the remote fetch with ETag, a backend outage, the empty-list guard, and name lookups.
- An end-to-end run with real BungeeCord (build 2118), the plugin, the dev endpoint and offline bots
  covered the kick message, linked, manual and bypass players, a restart from cache with the backend down, and dry-run mode.
  Bedrock was not tested end to end: that needs Geyser and Floodgate on the proxy and a Bedrock client.
- The web part builds. The Microsoft redirect itself can only be tried once the Azure app exists.
