# Dancecard quality gates. Keep these commands identical locally and in CI.
.PHONY: quality quality-lint quality-test
quality: quality-lint quality-test
	$(MAKE) dist DEFAULT_GOOS=linux DEFAULT_GOARCH=amd64

quality-lint: check-style
	@test -z "$$(gofmt -l server build)" || { echo "Run gofmt on the listed Go files and commit the result"; gofmt -l server build; exit 1; }

# Docker-backed integration tests are a separate gate; this target only runs
# unit/service tests plus real PostgreSQL store tests. Set DANCECARD_TEST_POSTGRES_DSN
# to a disposable test database. Include every production server package.
# Generated mock packages are test scaffolding, not shipped application code.
quality-test: apply
	@test -n "$$DANCECARD_TEST_POSTGRES_DSN" || { echo "Set DANCECARD_TEST_POSTGRES_DSN to a disposable PostgreSQL database"; exit 1; }
	sh build/check-go-coverage_test.sh
	@mkdir -p server/coverage
	SKIP_DOCKER_TESTS=1 $(GO) test -race -covermode=atomic -coverpkg="$$($(GO) list ./server/... | awk '!/\/mocks$$/' | paste -sd, -)" -coverprofile=server/coverage/unit.out ./server/...
	sh build/check-go-coverage.sh server/coverage/unit.out
	cd webapp && $(NPM) run test-ci

# The k3s Mattermost image has no shell or tar, so the bundle streams through
# local-mode mmctl on stdin, replacing any installed version. Plugin uploads
# are allowed only for the install, then restored to their previous value even
# when the install fails.
K3S_NAMESPACE ?= mattermost
K3S_DEPLOYMENT ?= mattermost
K3S_EXEC = kubectl -n $(K3S_NAMESPACE) exec deploy/$(K3S_DEPLOYMENT) -c mattermost
K3S_MMCTL = /mattermost/bin/mmctl --local

## Builds the plugin and installs and enables it on the k3s Mattermost pod.
.PHONY: deploy-k3s
deploy-k3s: dist
	@uploads=$$($(K3S_EXEC) -- $(K3S_MMCTL) config get PluginSettings.EnableUploads) || exit 1; \
	$(K3S_EXEC) -- $(K3S_MMCTL) config set PluginSettings.EnableUploads true || exit 1; \
	$(K3S_EXEC) -i -- $(K3S_MMCTL) plugin add --force /dev/stdin < dist/$(BUNDLE_NAME); status=$$?; \
	$(K3S_EXEC) -- $(K3S_MMCTL) config set PluginSettings.EnableUploads "$$uploads" || status=1; \
	[ $$status -eq 0 ] || exit $$status; \
	$(K3S_EXEC) -- $(K3S_MMCTL) plugin enable $(PLUGIN_ID)
