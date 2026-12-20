# Fork patches (kslamph/oh-my-cpa)

What this fork carries on top of upstream `WizisCool/oh-my-cpa`, and how to keep it
alive across upstream syncs. Upstream never touches this file, so it never conflicts.

Remotes: `origin` = `kslamph/oh-my-cpa` (this fork), `upstream` = `WizisCool/oh-my-cpa`.
Deploy branch: **`feat/api-key-model-access`**. Determine the current upstream base from Git and the running production build from the operations record; they can differ.

This fork replaced our CPA-Manager-Plus (CPAM) fork on LXC 115. The patches below are the
CPAM patches (see `~/goproj/CPA-Manager-Plus/FORK-PATCHES.md`) that OMC did not already have.
They pair with our CPA fork (`~/goproj/CLIProxyAPI`, branch `custom`).

| CPAM patch | In OMC |
|---|---|
| P1 per-API-key model access editor | **Ported** (O1) |
| P2 generic plugin-quota refresh | Native in OMC (`internal/quota/plugin.go`); nothing to port |
| P3 report quota refreshes to CPA routing | **Ported** (O2) |
| P4 plugin reset cards in the Accounts UI | **Display ported** (O3); the Reset action is not ported (see O3) |

## O1 - per-API-key model access (`local-only`)
- CPA side: needs our CPA patch P1 (`access.api-key-model-access`). Without it CPA refuses or
  ignores the section.
- Backend: `internal/cpa/management/client_providers.go` (`ClientKeyAccess`,
  `UpdateClientKeyAccess`), `internal/api/management_client_keys.go`
  (`PUT /v1/management/api-keys/{index}/model-access`, the list DTO's `allowed_models` /
  `denied_models`), `internal/api/state_coordinator.go` (the restriction rides the
  `client_keys` write-behind domain), `internal/operations/keys.go` (delete drops the entry),
  `internal/api/demo_policy.go`.
- Semantics: a replaced key carries its restriction to the new text; a deleted key drops it;
  an unrestricted key's edit never touches `access.api-key-model-access`. The mapping is
  written as a whole value (its keys are secrets, not path segments); both lists empty
  removes the section. CPA owns pattern matching.
- Known: the key list is written (PATCH) before the mapping (PUT/DELETE) in one change set, so
  for a few milliseconds a freshly renamed or created restricted key is unrestricted, and if the
  second request fails CPA reports a partial apply (the UI shows the error and the row can be
  saved again).
- Web: `apps/web/src/features/keys/ApiKeysPage.tsx` (two textareas, one pattern per line),
  `apps/web/src/features/keys/components/ApiKeysList.tsx` (Model access column),
  `apps/web/src/shared/api/client.ts`, i18n `keys.access_*`.
- Tests: `internal/api/management_client_keys_access_test.go`,
  `internal/cpa/management/client_quota_observation_test.go`,
  `apps/web/tests/api-keys-model-access.component.test.tsx`.
- Conflict hotspots: `management_client_keys.go`, `state_coordinator.go` (`projectedConfigState`
  clone/rebase), `ApiKeysPage.tsx`.
- Drop when: upstream OMC ships a per-key model ACL editor.

## O2 - report codex/claude quota reads to CPA routing (`local-only`)
- After a successful codex or claude read, `RefreshCredentialQuotaWith` posts the gating windows
  to CPA `POST /v8/management/routing/quota/observation` (best effort, 5 s timeout, errors
  ignored; an older CPA answers 404). Plugin credentials already report inside CPA's own quota
  fetch (`POST /plugins/:id/quota`), so they are skipped.
- Files: `internal/quota/observation.go` (+test), `internal/cpa/management/client_quota_observation.go`.
- Window selection mirrors CPAM P3: codex `five_hour`/`weekly`/`monthly`, claude `five_hour`/`seven_day`,
  standard scope, no model. Code-review, model-scoped and side-product limits are never reported.
  Re-check on sync: window ids in `codex.go` / `claude.go`.
- Requires our CPA patch P4. Drop when: CPA observes codex/claude quota itself.

## O3 - plugin reset cards (`local-only`, display only)
- `parsePluginQuotaPlan` reads `reset_cards_five_hour`, `reset_cards_week` and
  `reset_card:<five_hour|week>:<id>` (value = expiry epoch ms) from a plugin's summary into
  `plan.reset_cards`, and keeps them out of the 8-slot metric list.
- Web: `apps/web/src/features/quota/QuotaResetCards.tsx` draws one card per kind with the plugin's count and each card's expiry.
- **Not ported:** the CPAM "Reset quota" action (spends a card through CPA
  `POST /plugins/:id/quota/reset`). It was never exercised live in CPAM either; decide before adding.
- Tests: golden `internal/quota/testdata/golden/plugin/reset-cards.*`, `apps/web/tests/credential-quota.component.test.tsx`.

## O4 - CPAM history import tool (`local-only`, one-off)
- `cmd/omc-import-cpam`: replays CPA-Manager-Plus's `usage_events` into OMC's usage inbox so OMC's
  own pipeline decodes them (same event keys, so a replay is idempotent; same keyed client
  identity; pricing at read time). It restores each record's client key from CPAM's `api_key_hash`
  (CPAM stores the key redacted), attributes hashes with no current key to `-fallback-alias`,
  rebuilds records CPAM cut down to a token total (or never kept) from CPAM's columns, and replays
  only what precedes OMC's first live event. It takes the database lock, so OMC must be stopped.
- Run on 2026-11-18: 89,365 records (1,322 rebuilt, 87,364 matched, 2,001 to `pws-pi`), 36 s;
  per-key request, failure and token totals equal CPAM's on a rehearsal copy first.
- Drop when: CPAM history is no longer wanted.

## O5 - operator re-price of recorded requests (`local-only`, one-off tool)
- `Repository.RepriceUsage` + `cmd/omc-reprice`: re-prices already-priced requests of named models at
  the current price book, replaces cost/price version/tier, and adds the difference to the 15m,
  daily and local-daily facts in the same transaction. The schema trigger `usage_cost_no_reprice`
  is dropped inside each batch transaction and re-created from its stored SQL before commit.
  Upstream deliberately never re-prices (only unpriced requests); do not expose this in the UI.
- Run on 2026-11-18 for the deepseek models; the deployed OMC binary does not contain it (tool only).
- Drop when: upstream gains a re-price action.

## Dependency note
`github.com/googleapis/enterprise-certificate-proxy` is bumped v0.3.21 -> v0.3.22: upstream
retagged v0.3.21 (3 days after release) so the module no longer matches `go.sum`. Verified
against sum.golang.org. Drop when upstream OMC's own go.sum moves past v0.3.21.

## O8 - exclude HTTP 499 client aborts from provider health (`local-only`)
- Migration `082_usage_facts_client_aborts.sql` is comment-only; the Go hook `migrationHook(82)` (`internal/repository/migration_usage_facts_client_aborts.go`) adds `client_aborts` to `usage_facts_15m`, `usage_facts_daily` and `usage_facts_local_daily` only when `pragma table_info` does not list it (no historical backfill; old rows default to `0`). It was the fork's migration 072 until upstream v0.4.19 took 072 for `usage_ranking`; the fork's production database recorded the old 072, so the column already exists there. The facts column order is `peak_tps_milli, client_aborts` (upstream's 075 first).
- **Mandatory production pre-step (once, before the first start of a build that contains 082).** Order: stop OMC, take the runbook backup, run the conditional pre-step, start the new build.
  ```sql
  DELETE FROM schema_migrations WHERE version = 72 AND NOT EXISTS (SELECT 1 FROM sqlite_master WHERE type='table' AND name='usage_ranking_config');
  ```
  The recorded 72 is the fork's old migration; left in place, the runner treats upstream's `072_usage_ranking` as already applied and fails at 073 (`usage_ranking_github_avatar`, no table). The failure is atomic (each migration is one transaction), so skipping the pre-step leaves the database unchanged and only costs a restart. The condition makes the statement a no-op once upstream's 072 has run (`usage_ranking_config` exists), so repeating it after an upgrade, or after a rollback restore, is harmless; `TestMigration082PreStepIsIdempotentAfterUpgrade` pins that. With the pre-step, upstream 072-081 apply and 082 finds the columns present and does nothing, keeping every existing `client_aborts` value. The runbook backup taken before the deletion is the ONLY valid rollback copy for the old v0.4.18 binary: the automatic migration backup is taken after the deletion, so the old binary cannot start from it (it would re-apply the fork's 072 and fail on the duplicate column).
- Upstream 075 clears the derived `usage_facts_local_daily` grain when it backfills peaks (`clearLocalUsageFacts`, `usage_facts.go`); `client_aborts` in that table is rebuilt from `usage_facts_15m` by `EnsureLocalUsageFacts` (the 15m and daily values are untouched), so nothing is lost. `TestMigration082KeepsClientAbortsOnProductionStateAfterPreStep` covers it with a seeded facts checkpoint.
- `internal/repository/usage_facts.go` counts `failed = 1 AND fail_status_code = 499` into `client_aborts`; `QueryUsageProviderBuckets` exposes it on `UsageProviderBucketRow`; `foldProviderTraffic` (`internal/api/management_dashboard_providers.go`) subtracts `ClientAborts` from both `total` and `failure` so `GET /api/v1/management/dashboard/providers` (both the Dashboard Providers panel and Providers page `TrafficCell`) ignores client-initiated aborts without affecting Usage Events, Trends, or Dashboard KPI totals.
- Tests: `TestUsageFactsTrackClientAborts` (`internal/repository/usage_facts_test.go`), `TestMigration082*` (`internal/repository/migration_usage_facts_client_aborts_test.go`: fresh database, production state with and without the pre-step), `TestFoldProviderTrafficExcludesClientAborts` and `TestDashboardProvidersExcludesClientAbortsHTTP` (`internal/api/management_dashboard_providers_test.go`).

## O9 - routing map caller key identity (`local-only`)
- The live routing map's client column identifies a caller as client key + client program, heads the card with the client program and puts the key alias (else the server's stored display mask, as the request list's Key column shows it) on the second line, followed by the traffic this minute (`routing.rate`, e.g. `12 req/min`); the key truncates first so the rate always reads whole. Traffic without a caller key keeps upstream's program-only node, with its traffic on the second line. The key fingerprint (`api_group_key`) is identity only and is never rendered. No backend change: `GET /v1/usage/routing` already carries the alias, mask and fingerprint.
- Files: `apps/web/src/shared/types/usageRouting.ts` (new `callerIdOf` / `callerKeyNameOf`; `groupRoutes` uses `callerIdOf`; `nameOf` client branch sorts by key name, then program, with the node id as a stable tiebreak) and `apps/web/src/features/dashboard/components/routing/RoutingMap.tsx` (`nodeFace` client branch, plus the `showRate` line that keeps the rate beside the meta text). `clientIdOf`, `clientKeyOf` and `UNKNOWN_CLIENT` are unchanged; the node id still starts with `client:`. Tests: `apps/web/tests/logic/usage-routing.test.ts`.
- Drop when: upstream's routing map identifies callers by client key.
- Re-check on sync: `groupRoutes` and the `nodeFace` client branch.
- Known limit: after an alias rename, a row already in the one-minute window keeps the old label until its records age out (incremental reads only refresh rows with new traffic). An alias is shown as typed, as in the request list, so an alias must not contain a key.

## Retired
- O7 layered live routing graph (retired at the v0.4.26 sync): upstream PR `WizisCool/oh-my-cpa#814`
  (`4897c40d`) ships its own live routing graph in the Dashboard (`apps/web/src/features/dashboard/components/routing/`).
  Take upstream's; do not re-apply the fork's `RoutingMap` / `usageRouting` files. Upstream caps the
  topology at `MAX_ROUTING_ROWS = 4` rows per column (`routingLayout.ts`); the fork showed up to ten
  (fork fix `b2087773`), and that is not carried.

### Upstreamed in v0.4.18
- The caller's address instead of the tunnel connector: upstream PR `WizisCool/oh-my-cpa#800` (merged
  2026-11-29) lands the same ingestion path plus `security.NormalizeClientIP` and a
  `MaxForwardedForHops` fallback for a truncated chain. Take upstream's version; do not re-apply the
  fork's earlier commit.
- The delta colour setting: upstream PR `WizisCool/oh-my-cpa#796` (merged 2026-11-29) carries the
  same `riseHue` preference; upstream reworded the row to "Change colour" / "Red up, green down".
  Take upstream's version; do not re-apply the fork's earlier commit.

## Upstream release sync

1. Start from a clean local deploy-branch tip, including unpublished fork commits. Check the official GitHub release (stable, not draft or prerelease), read every skipped release's notes, and review CPA requirements, database migrations and all changed fork paths. Check the pinned dependency workaround above before dropping it.
2. Fetch only the selected tag from `upstream`, record its peeled commit, and verify it descends from the previously integrated upstream commit. Do not use `main`, a floating image tag, or rewrite the published fork branch. For example, with `TAG` set to the reviewed release:

   ```bash
   timeout 60 git fetch --no-tags upstream "refs/tags/$TAG:refs/tags/$TAG"
   git rev-parse "$TAG^{commit}"
   git switch -c "sync/$TAG" feat/api-key-model-access
   git merge --no-ff --no-commit "$TAG"
   ```

3. Preserve each applicable patch above. Treat overlapping routes, policy, config writes, quota, usage projections and locale keys as semantic review points even when Git auto-merges. Regenerate Swagger from merged source (`pnpm openapi:generate`); do not hand-merge generated JSON. Review ACL rename/delete, CPA quota observations, plugin reset cards, routing graph, import and repricing tests. Do not rerun operator data tools against production for a release.
4. Install pinned dependencies (`pnpm install --frozen-lockfile`), then run `pnpm verify`, `pnpm lint:go`, `pnpm verify:build` and `pnpm verify:browser:smoke` against fake CPA. Stop on a failed prerequisite. If browser smoke builds again, reuse the verified native artifact via `OMCPA_BROWSER_BINARY` where practical. Commit and promote only with operator authorization; promote the exact tested revision by fast-forward, never a second independently resolved merge. Pushing is separate.
5. Build a native fork binary from that clean committed revision. Record the fork version (`<upstream-tag>-custom.<n>`), full fork and upstream SHAs, build time, and artifact SHA-256. Never replace an existing custom version with different source. Deploy only with explicit authorization using the private runbook below.

## Release build (static, pure Go; the web bundle is embedded)
```bash
pnpm install --frozen-lockfile
pnpm build   # builds apps/web and syncs it into internal/web/dist (scripts/build/sync-web-dist.mjs)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -tags timetzdata \
  -ldflags "-s -w -X github.com/oh-my-cpa/oh-my-cpa/internal/config.BuildVersion=${VERSION:?set the reviewed fork version} \
  -X github.com/oh-my-cpa/oh-my-cpa/internal/config.BuildCommit=$(git rev-parse --short=12 HEAD) \
  -X github.com/oh-my-cpa/oh-my-cpa/internal/config.BuiltAt=$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  -o bin/oh-my-cpa ./cmd/oh-my-cpa
```
The flags mirror upstream's `scripts/release/native-release.mjs` (`createNativePlan`), narrowed to the one target.

## Deploy
Production is LXC 115 (`cpa-lxc`), reached with `ssh cpa-lxc` from the owner workstation (SSH alias for `root@10.10.90.15` via `ProxyJump cloudai`; the older `10.10.60.12` address is retired since the 2026-12-07 bridge migration). The OMC-only deployment runbook is `~/devops/docs/runbooks/omcpa-deploy.md`; it owns host preflight, backup, migration rehearsal, health checks and rollback. The separate CPA deploy runbook is for gateway changes. OMC and CPAM must never consume the same CPA usage queue concurrently. Compose and native deployment files now live in `deploy/compose` and `deploy/native`.

The first deploy of a build that contains migration 082 (v0.4.26 and later) needs the O8 conditional pre-step (see O8) with OMC stopped, after the runbook backup; that backup is the only rollback copy for the old binary.

## v0.4.26 sync state (branch `sync/v0.4.26`)
- Merged upstream `v0.4.26` (`1a53ab49`) into the v0.4.18 production base `2ed71486`. Upstream moved `web/` to `apps/web/` (`features/` and `shared/`) and `deploy/` into `deploy/compose` and `deploy/native`; nothing remains under top-level `web/`.
- Conflicts: O7 dropped (took upstream's `RoutingPanel`, `routingPackets` and the five `usageEvents.ts`; accepted deletion of the fork's `web/` routing files; `SignInStage` taken from upstream, with the fork's now-unused `auth.stage.*` catalog keys removed); `ApiKeysPage.tsx` and `QuotaResetCards.tsx` keep the fork hunks on upstream's new code; `plugin.go` imports both `slices` and `sort`; `usage_facts.go` keeps both `peak_tps_milli` and `client_aborts`; `migration_test.go` takes upstream's pre-070 seeding; `docs/openapi/swagger.json` regenerated.
- O8 migration renumbered 072 -> 082 (see O8; the production pre-step is mandatory).
- Re-check when dropping: O1, O2, O3, O4, O5, O8 and O9 are still absent upstream; the enterprise-certificate-proxy v0.3.22 pin is still needed (upstream still has v0.3.21).
- The deploy branch `feat/api-key-model-access` still lags at v0.4.16 (`9ce31fff`) and was not moved.

## O10 - route all Anthropic traffic through CPA with Claude Code fingerprints (`local-only`)
- Pairs with CPA patch P13 (`api_tools_claude.go`).
- Ensures omcpa never contacts `api.anthropic.com` or `platform.claude.com` directly with Go's standard HTTP/TLS stack or its own outbound proxy:
  - `probeProvider` (`internal/api/management_provider_probe.go`) and `pullProviderModels` (`internal/api/management_provider_models.go`) forward Anthropic host targets through CPA `POST /v8/management/requests/api-call` (passing `proxy_url` when set, otherwise inheriting CPA's global `proxy-url`), via `internal/api/management_provider_anthropic_proxy.go`.
  - `management.ApiCallRequest` (`internal/cpa/management/client_system.go`) gains `ProxyURL` (`proxy_url`).
  - `fetchClaudeQuota` (`internal/quota/service.go`) sends explicit `User-Agent: axios/1.15.2` and `Accept-Encoding: gzip, compress, deflate, br` on `/api/oauth/profile` and `/api/oauth/usage`, and aligns `ClaudeCLIUserAgent` to `claude-cli/2.1.321 (external, cli)`.
- Tests: `internal/api/management_provider_anthropic_proxy_test.go`, `internal/quota/...`.
- Drop when: upstream routes Anthropic provider probes and model pulls through CPA's `api-call` endpoint and sets explicit Claude Code / Axios headers on Claude OAuth quota calls.

## v0.4.30 sync state (branch `sync/v0.4.30`)
- Merged upstream `v0.4.30` (`9ceeaf5b`) into `sync/v0.4.26` (`163a9e68`), then merged `feat/routing-caller-key` (`f5b94606`, O9).
- Conflicts (2): `apps/web/src/shared/i18n/locales/zh/logs.ts` (kept O1's `audit.action.api_key.model_access` alongside upstream's `凭据` wording) and `internal/api/state_coordinator.go` (kept upstream's `ClientAPIKeysFromView` while still loading O1's `ClientKeyModelAccess` via `client.ClientKeyAccess`).
- Carries O1, O2, O3, O4, O5, O8, O9 (routing caller key), and new O10 (Anthropic CPA proxy + Claude Code fingerprints).

## v0.4.31 sync state (branch `sync/v0.4.31`)
- Merged upstream `v0.4.31` (`f5b21f1b`) into `sync/v0.4.30` (`8a31dcd0`) with zero conflicts (10 overlapping files auto-merged and semantically verified; `docs/openapi/swagger.json` regenerated via `pnpm openapi:generate`).
- No new database migrations (stays at schema 82); upstream #1047 (file-backed API-key plugin credential profiles) landed upstream.
- Carries O1, O2, O3, O4, O5, O8, O9, O10, and the `enterprise-certificate-proxy v0.3.22` pin (upstream still pins `v0.3.21`).

## v0.5.0 sync state (branch `sync/v0.5.0`)
- Merged upstream `v0.5.0` (`2adc343b`) into `sync/v0.4.31` (`37080700`). Upstream retires `/v0/management` reads and requires CPA v8.1.29+; the CPA `custom` branch base (v8.1.31) satisfies this.
- Conflicts (11): the six `config.ts` locales and `zh-Hant/logs.ts` keep O1's keys beside upstream's wording; `client_providers.go` keeps O1's block and accepts upstream's deletion of `OpenAICompatibilityResponse`; `state_coordinator.go` keeps upstream's `RoutingSettings`, drops the retired `RuntimeRevision`, and keeps O1's `ClientKeyModelAccess` fields; `management_providers_test.go` keeps the O10 `api-call` case beside upstream's `/v0/management/` 404; `QuotaResetCards.tsx` re-lands O3's plugin groups on upstream's #1093 structure (plugin cards now use the `limit`/`credit` classes).
- Semantic fixes beyond textual conflicts: O2's skip guard now follows the read's resolved `route.IsPlugin` (upstream renamed `isPluginQuotaFile` to the exported, refined `IsPluginQuotaFile`); the plugin reset-cards golden gains upstream's window `group` field; the O1 write test expects the v8 `config.yaml` read.
- No new database migrations upstream (schema stays at fork 82; no O8 re-verification beyond the merge). `docs/openapi/swagger.json` regenerated.
- Re-check when dropping: O1, O2, O3, O4, O5, O8, O9 and O10 are still absent upstream; the enterprise-certificate-proxy v0.3.22 pin is still needed.
