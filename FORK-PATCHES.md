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
- Web: `web/src/pages/ApiKeysPage.tsx` (two textareas, one pattern per line),
  `components/keys/ApiKeysList.tsx` (Model access column), `api/client.ts`, i18n `keys.access_*`.
- Tests: `internal/api/management_client_keys_access_test.go`,
  `internal/cpa/management/client_quota_observation_test.go`,
  `web/tests/api-keys-model-access.component.test.tsx`.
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
- Web: `QuotaResetCards.tsx` draws one card per kind with the plugin's count and each card's expiry.
- **Not ported:** the CPAM "Reset quota" action (spends a card through CPA
  `POST /plugins/:id/quota/reset`). It was never exercised live in CPAM either; decide before adding.
- Tests: golden `internal/quota/testdata/golden/plugin/reset-cards.*`, `web/tests/credential-quota.component.test.tsx`.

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

## O6 - the caller's address, not the connector's (`local-only`, read-side)
- CPA behind a tunnel connects from loopback and names the caller only in
  `resolved_client_ip`, which it publishes when `server.trusted-proxies` trusts that connector
  (`["127.0.0.1", "::1"]`, set on LXC 115 on 2026-11-18). Ingestion keeps that address in
  `usage_events.client_ip` (`internal/usage/decode.go`, `clientAddress`), falling back to the raw
  peer for a gateway that does not publish it.
- Records written before that change - and queue records CPA produced before it - still hold the
  loopback peer. The detail projection reads the last hop of their stored `x_forwarded_for` chain
  instead (`internal/usage/client_address.go`, used by `projectUsageEventDetail`). No backfill:
  the stored history is untouched, and the chain's rightmost entry is the one the outermost
  trusted proxy appended, so an entry the caller wrote itself cannot win.
- The drawer's X-Forwarded-For row keeps showing the whole chain as received.
- Tests: `internal/usage/decode_test.go`, `internal/api/usage_events_test.go`.
- Drop when: upstream OMC resolves the caller address itself.

## Dependency note
`github.com/googleapis/enterprise-certificate-proxy` is bumped v0.3.21 -> v0.3.22: upstream
retagged v0.3.21 (3 days after release) so the module no longer matches `go.sum`. Verified
against sum.golang.org. Drop when upstream OMC's own go.sum moves past v0.3.21.

## O7 - layered live routing graph (`local-only`)
- The Dashboard groups live routing as client → requested model → provider. Keep the shared event derivation, graph, skeleton and labels together. Verify the graph and its logic tests when upstream changes Dashboard layout, usage events or translations.

## O8 - exclude HTTP 499 client aborts from provider health (`local-only`)
- Migration `072_usage_facts_client_aborts.sql` adds `client_aborts` to `usage_facts_15m`, `usage_facts_daily` and `usage_facts_local_daily` (no historical backfill; old rows default to `0`).
- `internal/repository/usage_facts.go` counts `failed = 1 AND fail_status_code = 499` into `client_aborts`; `QueryUsageProviderBuckets` exposes it on `UsageProviderBucketRow`; `foldProviderTraffic` (`internal/api/management_dashboard_providers.go`) subtracts `ClientAborts` from both `total` and `failure` so `GET /api/v1/management/dashboard/providers` (both the Dashboard Providers panel and Providers page `TrafficCell`) ignores client-initiated aborts without affecting Usage Events, Trends, or Dashboard KPI totals.
- Tests: `TestUsageFactsTrackClientAborts` (`internal/repository/usage_facts_test.go`), `TestFoldProviderTrafficExcludesClientAborts` and `TestDashboardProvidersExcludesClientAbortsHTTP` (`internal/api/management_dashboard_providers_test.go`).

## Upstream release sync

1. Start from a clean local deploy-branch tip, including unpublished fork commits. Check the official GitHub release (stable, not draft or prerelease), read every skipped release's notes, and review CPA requirements, database migrations and all changed fork paths. Check the pinned dependency workaround above before dropping it.
2. Fetch only the selected tag from `upstream`, record its peeled commit, and verify it descends from the previously integrated upstream commit. Do not use `main`, a floating image tag, or rewrite the published fork branch. For example, with `TAG` set to the reviewed release:

   ```bash
   timeout 60 git fetch --no-tags upstream "refs/tags/$TAG:refs/tags/$TAG"
   git rev-parse "$TAG^{commit}"
   git switch -c "sync/$TAG" feat/api-key-model-access
   git merge --no-ff --no-commit "$TAG"
   ```

3. Preserve each applicable patch above. Treat overlapping routes, policy, config writes, quota, usage projections and locale keys as semantic review points even when Git auto-merges. Regenerate Swagger from merged source (`pnpm openapi:generate`); do not hand-merge generated JSON. Review ACL rename/delete, CPA quota observations, plugin reset cards, caller IP, routing graph, import and repricing tests. Do not rerun operator data tools against production for a release.
4. Install pinned dependencies (`pnpm install --frozen-lockfile`), then run `pnpm verify`, `pnpm lint:go`, `pnpm verify:build` and `pnpm verify:browser:smoke` against fake CPA. Stop on a failed prerequisite. If browser smoke builds again, reuse the verified native artifact via `OMCPA_BROWSER_BINARY` where practical. Commit and promote only with operator authorization; promote the exact tested revision by fast-forward, never a second independently resolved merge. Pushing is separate.
5. Build a native fork binary from that clean committed revision. Record the fork version (`<upstream-tag>-custom.<n>`), full fork and upstream SHAs, build time, and artifact SHA-256. Never replace an existing custom version with different source. Deploy only with explicit authorization using the private runbook below.

## Release build (static, pure Go; the web bundle is embedded)
```bash
pnpm install --frozen-lockfile
pnpm build   # builds the web bundle and syncs it into internal/web/dist (scripts/sync-web-dist.mjs)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
  -ldflags "-s -w -X github.com/oh-my-cpa/oh-my-cpa/internal/config.BuildVersion=${VERSION:?set the reviewed fork version} \
  -X github.com/oh-my-cpa/oh-my-cpa/internal/config.BuildCommit=$(git rev-parse --short=12 HEAD) \
  -X github.com/oh-my-cpa/oh-my-cpa/internal/config.BuiltAt=$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  -o bin/oh-my-cpa ./cmd/oh-my-cpa
```

## Deploy
Production is LXC 115. The OMC-only deployment runbook is `~/devops/docs/runbooks/omcpa-deploy.md`; it owns host preflight, backup, migration rehearsal, health checks and rollback. The separate CPA deploy runbook is for gateway changes. OMC and CPAM must never consume the same CPA usage queue concurrently.
