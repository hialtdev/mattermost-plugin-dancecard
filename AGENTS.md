# Dancecard development guidelines

Dancecard is a Mattermost calendar plugin with a Go server (`server/`) and a React/TypeScript webapp (`webapp/`). Read the subsystem guidelines before editing either directory. Technical requirements are in `docs/`.

## Commands

While iterating, run the narrow command; `make test` and `make check-style` reinstall Go tools first, and `make test` also rebuilds the bundle.

```bash
SKIP_DOCKER_TESTS=1 go test ./server/...       # server unit tests only
go test ./server/command -run TestHandle      # single test
cd webapp && npx jest src/manifest.test.tsx    # single webapp test
go vet ./... && golangci-lint run ./...        # server lint
cd webapp && npm run lint && npm run check-types
make test                                      # full check before pushing
make mock                                      # regenerate mocks after changing command.Command
```

`make help` lists the rest (deploy, watch, release bumps, debugger attach).

## Architecture

- `plugin.json` is the source of truth for ID, version, and settings. `make apply` generates `server/manifest.go` and `webapp/src/manifest.ts` from it; both are gitignored, so never edit them. A fresh checkout doesn't compile until `make apply` runs. Never edit `dist/`, `server/dist/` or `webapp/dist/`.
- Project-specific make targets go in `build/custom.mk`.
- `min_server_version` is 11.7.0, the oldest supported ESR. Don't use plugin API methods, host webapp exports or React 19 APIs newer than that without bumping it. CI runs the integration tests against that server version.

## Rules that apply everywhere

- The server only authenticates plugin requests. Every route and command that touches data checks the user's permission on that object, on the server; hiding UI is not a check.
- Anything that changes state uses POST, PUT, PATCH or DELETE. The server's CSRF check doesn't cover GET.
- Never send internal errors to clients or write secrets, tokens or message content to logs.
- Don't add dependencies the host, Compass or the standard library already provide. Fix CodeQL alerts instead of adding exclusions to `.github/codeql/codeql-config.yml`; the only one is `go/log-injection`, which the server excludes too.
- In GitHub workflows, pin third-party actions to a commit SHA with the version in a comment, and start from `permissions: {}`.
