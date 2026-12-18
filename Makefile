USER_GROUP := $(shell id -u):$(shell id -g)
GOPATH := $(shell go env GOPATH 2> /dev/null)
GOBIN := $(GOPATH)/bin

UPSTREAM_OWNER := $(shell scripts/git/upstream_owner.sh)
COMMIT := $(shell scripts/git/commit.sh)
# DSS_VERSION_TAG determines the version of the DSS and is baked into
# the executable using linker flags. If the commit is not a tag,
# the version_tag will contain information about the closest tag
# (ie v0.0.1-g6a64c20, see RELEASE.md for more details).
DSS_VERSION_TAG := $(shell scripts/git/version.sh dss)


# Build and version information is baked into the executable itself.
BUILD_LDFLAGS := -X github.com/interuss/dss/pkg/build.time=$(shell date -u '+%Y-%m-%d.%H:%M:%S') -X github.com/interuss/dss/pkg/build.commit=$(COMMIT) -X github.com/interuss/dss/pkg/build.host=$(shell hostname)
VERSION_LDFLAGS := -X github.com/interuss/dss/pkg/version.tag=$(DSS_VERSION_TAG) -X github.com/interuss/dss/pkg/version.commit=$(COMMIT)
LDFLAGS := $(BUILD_LDFLAGS) $(VERSION_LDFLAGS)

# Where test coverage data will be written to
COVERDATA_DIR := $(shell pwd)/build/dev/startup/coverdata

ifeq ($(OS),Windows_NT)
  detected_OS := Windows
else
  detected_OS := $(shell uname -s)
endif

.PHONY: interuss
interuss:
	go install $(EXTRA_GO_INSTALL_FLAGS) -ldflags "$(LDFLAGS)" ./cmds/...

go-mod-download: go.mod
	go mod download

go.mod:
	go mod tidy

.PHONY: format
format: go-format python-format

.PHONY: go-format
go-format:
	gofmt -s -w .

.PHONY: lint
lint: python-lint shell-lint go-lint terraform-lint

.PHONY: check-hygiene
check-hygiene: python-lint hygiene shell-lint go-lint

.PHONY: python-lint
python-lint:
	docker run --rm -u "$(USER_GROUP)" --entrypoint uvx \
	    -e HOME=/tmp \
	    -v "$(CURDIR):/app" -w /app \
		ghcr.io/astral-sh/uv:python3.14-alpine \
		ruff@0.17.1 check
	docker run --rm -u "$(USER_GROUP)" --entrypoint uvx \
	    -e HOME=/tmp \
	    -v "$(CURDIR):/app" -w /app \
		ghcr.io/astral-sh/uv:python3.14-alpine \
		ruff@0.17.1 format --check

.PHONY: python-format
python-format:
	docker run --rm -u "$(USER_GROUP)" --entrypoint uvx \
	    -e HOME=/tmp \
	    -v "$(CURDIR):/app" -w /app \
		ghcr.io/astral-sh/uv:python3.14-alpine \
		ruff@0.17.1 check --fix
	docker run --rm -u "$(USER_GROUP)" --entrypoint uvx \
	    -e HOME=/tmp \
	    -v "$(CURDIR):/app" -w /app \
		ghcr.io/astral-sh/uv:python3.14-alpine \
		ruff@0.17.1 format

.PHONY: hygiene
hygiene:
	test/repo_hygiene/repo_hygiene.sh

.PHONY: shell-lint
shell-lint:
	echo "===== Checking DSS shell lint =====" && find . -name '*.sh' | grep -v '^./interfaces/astm-utm' | git check-ignore --stdin --no-index -n -v --non-matching | grep '^::' | cut -f2 | xargs docker run --rm -v $(CURDIR):/dss -w /dss koalaman/shellcheck:v0.11.0 -x

.PHONY: go-lint
go-lint:
	echo "===== Checking Go lint (except for *.gen.go files) =====" && docker run --rm -v $(CURDIR):/dss -w /dss golangci/golangci-lint:v2.15.0 golangci-lint run -v

.PHONY: terraform-lint
terraform-lint:
	docker run --rm -w /opt/dss -v ./deploy:/opt/dss/deploy -v ./release/infrastructure:/opt/dss/release/infrastructure -e TF_LOG=TRACE hashicorp/terraform fmt -recursive -check
	./deploy/infrastructure/utils/generate_terraform_variables.sh --lint

# This mirrors the hygiene-tests continuous integration workflow job (.github/workflows/ci.yml)
.PHONY: hygiene-tests
hygiene-tests: check-hygiene

# This mirrors the infra-hygiene-tests continuous integration workflow job (.github/workflows/ci.yml)
.PHONY: hygiene-infrastructure-tests
hygiene-infrastructure-tests: terraform-lint evaluate-helm evaluate-tanka

# --- Targets to autogenerate Go code for OpenAPI-defined interfaces ---
.PHONY: apis
apis: example_apis dummy_oauth_api dss_apis

openapi-to-go-server:
	docker image build -t interuss/openapi-to-go-server ./interfaces/openapi-to-go-server

dss_apis: openapi-to-go-server
	docker container run -u "$(USER_GROUP)" --rm \
	    -v "$(CURDIR)/interfaces/admin/admin.yaml:/resources/adminv1.yaml" \
      	-v "$(CURDIR)/interfaces/aux_/aux_.yaml:/resources/auxv1.yaml" \
      	-v "$(CURDIR)/interfaces/astm-utm/Protocol/utm.yaml:/resources/scdv1.yaml" \
      	-v "$(CURDIR)/interfaces/rid/v1/remoteid/augmented.yaml:/resources/ridv1.yaml" \
        -v "$(CURDIR)/interfaces/rid/v2/remoteid/updated.yaml:/resources/ridv2.yaml" \
        -v "$(CURDIR)/interfaces/automated_testing_interfaces/versioning/versioning.yaml:/resources/versioningv1.yaml" \
	    -v "$(CURDIR)/:/resources/src" \
			interuss/openapi-to-go-server \
		  		--api_import github.com/interuss/dss/pkg/api \
				--api /resources/adminv1.yaml#group,eviction \
    	      	--api /resources/auxv1.yaml#dss \
    	      	--api /resources/scdv1.yaml#dss \
				--api /resources/ridv1.yaml#dss \
              	--api /resources/ridv2.yaml#dss@ridv2/rid/v2 \
              	--api /resources/versioningv1.yaml \
    	      	--client adminv1 \
	      	    --api_folder /resources/src/pkg/api

example_apis: openapi-to-go-server
	$(CURDIR)/interfaces/openapi-to-go-server/generate_example.sh

dummy_oauth_api: openapi-to-go-server
	docker container run --rm \
		-v $(CURDIR)/interfaces/dummy-oauth/dummy-oauth.yaml:/resources/dummy-oauth.yaml \
		-v $(CURDIR)/cmds/dummy-oauth:/resources/output \
		interuss/openapi-to-go-server \
			--api_import github.com/interuss/dss/cmds/dummy-oauth/api \
			--api /resources/dummy-oauth.yaml \
			--api_folder /resources/output/api
# ---

# --- Targets to autogenerate Go code for Protocol Buffers definitions ---
PROTO_FILES := $(shell find interfaces/raft -name '*.proto')

.PHONY: protos
protos: protoc-go
	docker container run -u "$(USER_GROUP)" --rm \
		-v "$(CURDIR):/dss" -w /dss \
		interuss/dss-protoc-go \
			-I interfaces/raft \
			--go_out=. --go_opt=module=github.com/interuss/dss \
			--connect-go_out=. --connect-go_opt=module=github.com/interuss/dss \
			$(PROTO_FILES)

# The Go version, protoc-gen-go and protoc-gen-connect-go must match the go, google.golang.org/protobuf and
# connectrpc.com/connect versions in go.mod.
# TODO: pass the Go version the same way to the other Docker images building Go code to keep them in sync with go.mod.
protoc-go:
	docker image build \
		--build-arg GO_VERSION=$$(go list -m -f '{{.GoVersion}}') \
		--build-arg PROTOC_GEN_GO_VERSION=$$(go list -m -f '{{.Version}}' google.golang.org/protobuf) \
		--build-arg PROTOC_GEN_CONNECT_GO_VERSION=$$(go list -m -f '{{.Version}}' connectrpc.com/connect) \
		-t interuss/dss-protoc-go ./build/protoc-go
# ---

.PHONY: check-dss
check-dss: test-go-units test-go-units-crdb test-e2e

.PHONY: test-go-units
test-go-units:
	go test -cover -ldflags "$(LDFLAGS)" -count=1 -v ./pkg/... ./cmds/... -coverpkg=./... -test.gocoverdir=$(COVERDATA_DIR)

.PHONY: test-go-units-crdb
test-go-units-crdb: cleanup-test-go-units-crdb
	@docker run -d --name dss-crdb-for-testing -p 26257:26257 -p 8080:8080  cockroachdb/cockroach:v24.1.3 start-single-node --insecure > /dev/null
	@until [ -n "`docker logs dss-crdb-for-testing | grep 'nodeID'`" ]; do echo "Waiting for CRDB to be ready"; sleep 3; done;
	go run ./cmds/db-manager/main.go migrate --schemas_dir ./build/db_schemas/rid --db_version latest --datastore_host localhost
	go run ./cmds/db-manager/main.go migrate --schemas_dir ./build/db_schemas/scd --db_version latest --datastore_host localhost
	go run ./cmds/db-manager/main.go migrate --schemas_dir ./build/db_schemas/aux_ --db_version latest --datastore_host localhost
	go test -cover -count=1 -v ./pkg/rid/store/sqlstore --datastore_host localhost --datastore_port 26257 --datastore_ssl_mode disable --datastore_user root -test.gocoverdir=$(COVERDATA_DIR)
	go test -cover -count=1 -v ./pkg/scd/store/sqlstore --datastore_host localhost --datastore_port 26257 --datastore_ssl_mode disable --datastore_user root -test.gocoverdir=$(COVERDATA_DIR)
	go test -cover -count=1 -v ./pkg/aux_/store/sqlstore --datastore_host localhost --datastore_port 26257 --datastore_ssl_mode disable --datastore_user root -test.gocoverdir=$(COVERDATA_DIR)
	@docker stop dss-crdb-for-testing > /dev/null
	@docker rm dss-crdb-for-testing > /dev/null

.PHONY: cleanup-test-go-units-crdb
cleanup-test-go-units-crdb:
	@docker stop dss-crdb-for-testing > /dev/null 2>&1 || true
	@docker rm dss-crdb-for-testing > /dev/null 2>&1 || true

LOCAL_RUN_SCRIPT ?= build/dev/run_locally.sh

.PHONY: build-dss
build-dss:
	build/dev/run_locally.sh build

test-e2e: down-locally build-dss start-locally probe-locally evict-locally security-locally collect-local-logs down-locally

tag:
	scripts/tag.sh $(UPSTREAM_OWNER)/dss/v$(VERSION)

.PHONY: restart-all
restart-all: build-dss down-locally start-locally

.PHONY: start-locally
start-locally:
	@test ${COMPOSE_PROFILES} || echo "\033[0;96mTo start Yugabyte datastore, set the docker compose profile to with-yugabyte. Example using env variable: export COMPOSE_PROFILES=with-yugabyte\033[0m"
	$(LOCAL_RUN_SCRIPT) up -d

.PHONY: probe-locally
probe-locally:
	build/dev/probe_locally.sh

.PHONY: evict-locally
evict-locally:
	build/dev/evict_locally.sh

.PHONY: security-locally
security-locally:
	build/dev/security_locally.sh

.PHONY: qualify-locally
qualify-locally:
	build/dev/qualify_locally.sh

.PHONY: collect-local-logs
collect-local-logs:
	docker logs dss_sandbox-local-dss-core-service-1 2> core-service-for-testing.log

.PHONY: clean-coverage-data
clean-coverage-data:
	rm -f $(COVERDATA_DIR)/*
	rm -f coverage.out
	rm -f go-coverage.html
	rm -f coverage.lcov
	rm -rf lcov-coverage

.PHONY: coverage-report-go
coverage-report-go:
	go tool covdata textfmt -i=$(COVERDATA_DIR) -o=coverage.out
	go tool cover -html coverage.out -o go-coverage.html

.PHONY: coverage-report-lcov
coverage-report-lcov: coverage-report-go
	gcov2lcov -infile coverage.out -outfile coverage.lcov
	genhtml coverage.lcov -o lcov-coverage/

.PHONY: collect-coverage
collect-coverage:
	# Issuing make commands explicitly, as we need to repeat 'down-locally'
	make clean-coverage-data down-locally
	make test-go-units test-go-units-crdb
	make start-locally
	make probe-locally qualify-locally
	make down-locally
	make coverage-report-go

.PHONY: stop-locally
stop-locally:
	$(LOCAL_RUN_SCRIPT) stop

.PHONY: down-locally
down-locally:
	$(LOCAL_RUN_SCRIPT) down

# This mirrors the dss-tests continuous integration workflow job (.github/workflows/ci.yml)
.PHONY: dss-tests
dss-tests: test-go-units test-go-units-crdb build-dss down-locally start-locally probe-locally collect-local-logs down-locally

# Lint the Helm chart and render it for every datastore and cloud provider
.PHONY: evaluate-helm
evaluate-helm:
	test/helm/evaluate.sh

.PHONY: evaluate-tanka
evaluate-tanka:
	docker container run --rm -v $(CURDIR)/deploy/services/tanka:/deploy/services/tanka grafana/tanka show --dangerous-allow-redirect /deploy/services/tanka/examples/minimum
	docker container run --rm -v $(CURDIR)/deploy/services/tanka:/deploy/services/tanka grafana/tanka show --dangerous-allow-redirect /deploy/services/tanka/examples/schema_manager

# This reproduces the entire continuous integration workflow (.github/workflows/ci.yml)
.PHONY: presubmit
presubmit: hygiene-tests hygiene-infrastructure-tests dss-tests

# Build documentation
.PHONY: build-docs
build-docs:
	docker build -f Dockerfile.docs . -t dss-docs

# Serve documentation locally
.PHONY: local-doc
local-doc: build-docs
	docker run --rm -it -p 8888:8000 -v $(CURDIR):/app/:ro dss-docs

# Build the documentation the way it is published, failing on any warning
# (broken links or anchors, missing pages).
.PHONY: check-docs
check-docs: build-docs
	docker run --rm -v $(CURDIR):/app/:ro dss-docs mkdocs build --strict --site-dir /tmp/site

# Generation of documentation's assets
SOURCES_GV = $(wildcard docs/assets/*.gv)
OBJECTS_GV = $(patsubst docs/assets/%.gv, docs/assets/generated/%.png, $(SOURCES_GV))
SOURCES_PUML = $(wildcard docs/assets/*.puml)
OBJECTS_PUML = $(patsubst docs/assets/%.puml, docs/assets/generated/%.png, $(SOURCES_PUML))

docs/assets/generated/%.png: docs/assets/%.gv
	dot -Tpng $< -o $@

docs/assets/generated/%.png: docs/assets/%.puml
	plantuml -o generated $<

doc-assets: $(OBJECTS_GV) $(OBJECTS_PUML)

# Automatic rebuilding of assets
.PHONY: doc-assets-watch
doc-assets-watch:
	while inotifywait -e modify docs/assets/*; do make doc-assets; done
