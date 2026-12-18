# CI quality gates

CI validates source and builds an installable plugin.

## Gates

GitHub Actions runs quality checks on the public release branch. Node and Go versions come from `.nvmrc` and `go.mod`. The quality job starts a disposable PostgreSQL service.

1. Install locked frontend dependencies with `npm ci`, then generate manifests.
2. Run the starter's existing ESLint, TypeScript, `go vet`, golangci-lint and
   Go formatting checks.
3. Run server unit/service tests and real PostgreSQL store tests with the race detector.
   A disposable PostgreSQL service supplies the latter, with isolated test schemas. Require **80% statement
   coverage**, aggregated over all production `server/` packages, including
   packages without tests. Generated mock packages are excluded. Duplicate
   coverage blocks from different test binaries are combined. Empty or invalid
   reports fail; the threshold uses unrounded statement counts.
4. Run Jest with **80% statements, branches, functions and lines**, each checked
   independently across all production frontend source, including unimported
   files. Declarations, test helpers and the generated manifest are excluded;
   Jest also excludes test files from instrumentation.
5. Build the plugin archive in `dist/` only after all checks pass.

Coverage files stay in `server/coverage/` and `webapp/coverage/`; Jest also emits
LCOV and JSON summaries. The CI logs print coverage and identify failing gates.
The coverage gate includes the SQL store and schema runner; SQL tests must run
against the disposable database. Skipping them does not lower/exclude their denominator.

Jest retains `--detectOpenHandles` without `--forceExit`, so leaked handles remain
visible and can keep the process alive until the job's 45-minute timeout.
Dependency audit gates are not enabled yet.

## Run locally

Use the repository's pinned Go and Node versions, then:

```sh
cd webapp && npm ci && cd ..
docker run --rm -d --name dancecard-quality-pg -p 127.0.0.1:55432:5432 \
  -e POSTGRES_USER=dancecard_test -e POSTGRES_PASSWORD=dancecard-test-only \
  -e POSTGRES_DB=dancecard_test postgres:15-alpine
# Wait until pg_isready reports ready, then:
export DANCECARD_TEST_POSTGRES_DSN='postgres://dancecard_test:dancecard-test-only@127.0.0.1:55432/dancecard_test?sslmode=disable'
make quality
docker stop dancecard-quality-pg
```

`make quality-lint` runs only static checks. `make quality-test` runs unit/service and SQL store tests
and the exact same coverage thresholds as CI. The Go gate's own regression
checks cover the exact threshold, a just-below-threshold result, malformed and
empty profiles, and duplicate blocks with different execution counts.

Mattermost Docker-backed integration tests also run in CI. To test the oldest supported Mattermost version:

```sh
MM_TEST_IMAGE="mattermost/mattermost-enterprise-edition:$(node -p 'require("./plugin.json").min_server_version')" make test
```
