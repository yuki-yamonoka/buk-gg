# BukWhitelist (BungeeCord)

Proxy-level whitelist for the BUK network. It checks players by UUID when they log in.
A player gets in if their UUID is in one of three lists:

- **linked**: fetched from buk.gg (`GET /proxy/whitelist`), i.e. everyone who linked a
  Microsoft account. That gives the Java UUID plus the Floodgate UUID for Bedrock.
- **manual**: added by an admin with `/bukwl add` (e.g. guests, or an imported `whitelist.json`).
- **bypass**: ops and staff, `/bukwl bypass add`.

Design and the account-linking side: [`../docs/minecraft-whitelist.md`](../docs/minecraft-whitelist.md).

## Build

```
mvn -B package        # Java 17+, gives target/BukWhitelist-<version>.jar
```

Built and tested against `bungeecord-api` 1.21-R0.4 (Maven Central). Ran on BungeeCord
build 2118 locally; Fate runs build 2111.

## Install (not done on Fate yet: needs David's go-ahead)

1. Copy the jar to `plugins/` and start the proxy once. It writes `plugins/BukWhitelist/config.yml`.
2. Set `backend.url`. Put the proxy key in env `BUKWL_API_KEY` (preferred) or `backend.api-key`.
   The key must match the backend's `PROXY_API_KEY`. Keep it in 1Password, never in git.
3. Keep `enforce: false` at first. The log then shows `[dry run] would deny ...` for each player
   who would be kicked. Import existing whitelists:
   `bukwl import /home/mc/servers/lobby/whitelist.json` (console only).
4. When the dry-run log looks right, set `enforce: true` and run `/bukwl reload`.

Bedrock players can only reach the proxy if Geyser + Floodgate are installed on it. Floodgate's
`username-prefix` should match `lookup.floodgate-prefix` (default `.`).

## Behaviour

- The check runs at `LoginEvent`, by UUID only. Names are display data.
- The linked list refreshes every `refresh-seconds` (default 60, with ETag, so it's cheap)
  and is saved to `cache.json`. If buk.gg is down, the last list stays in use, also across
  proxy restarts.
- An empty list from the backend is ignored while the cache has players
  (`allow-empty-remote: false`). That way a broken backend cannot lock everyone out.
- With no data at all (first start, backend unreachable, no cache), only manual and bypass
  players get in, unless `fail-open-without-data: true`.
- If `lists.json` can't be read, the plugin won't change it until it is fixed and reloaded.
  So a bad file is never overwritten.

## Commands

Permission `bukwhitelist.admin` (give it through LuckPerms). The console can always run them.

| command | what it does |
| --- | --- |
| `/bukwl status` | mode, list sizes, last successful refresh, last error |
| `/bukwl reload` | re-read config.yml and lists.json |
| `/bukwl refresh` | fetch from buk.gg now |
| `/bukwl list [manual\|bypass\|linked]` | show a list (first 50) |
| `/bukwl add <java name\|uuid>` | add to manual (name via Mojang API) |
| `/bukwl addbedrock <gamertag>` | add a Bedrock player (XUID via GeyserMC API, Floodgate UUID) |
| `/bukwl remove <name\|uuid>` | remove from manual |
| `/bukwl bypass add\|remove <java name\|uuid>` | manage the ops bypass |
| `/bukwl import <path>` | import a vanilla whitelist.json into manual (console only) |

Removing someone who is linked on buk.gg only takes them out of the manual list.
To remove a link, it has to go in buk.gg.

## Local end-to-end test

`backend/cmd/devwhitelist` serves the real proxy endpoint from memory, with no Firestore or login.
The test run used it with an offline-mode BungeeCord and protocol bots, and checked these cases:

- a linked player gets past the whitelist;
- an unknown player gets the kick message;
- bypass and manual adds and removals work live;
- a restart with the backend down still uses the cache;
- dry-run mode lets everyone in and logs who it would have denied.
