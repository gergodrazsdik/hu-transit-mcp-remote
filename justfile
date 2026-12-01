# hu-transit-mcp-remote task runner. `just` lists the recipes.

set shell := ["bash", "-euo", "pipefail", "-c"]

export GOTOOLCHAIN := "local"

image := "localhost/hu-transit-mcp:dev"

# List the recipes
default:
    @just --list --unsorted

# Check that the tools are installed and print install hints
[group('meta')]
doctor:
    #!/usr/bin/env bash
    set -uo pipefail
    missing=0
    check() {
      if command -v "$1" >/dev/null 2>&1; then
        printf '  ok       %s\n' "$1"
      else
        printf '  MISSING  %-22s %s\n' "$1" "$2"
        missing=1
      fi
    }
    echo "Repository:"
    check git                  "https://git-scm.com/downloads"
    check just                 "https://just.systems/man/en/packages.html"
    check lefthook             "https://lefthook.dev/installation/"
    echo "Linters:"
    check markdownlint-cli2    "npm install -g markdownlint-cli2"
    check yamllint             "uv tool install yamllint"
    check typos                "uv tool install typos"
    check editorconfig-checker "https://github.com/editorconfig-checker/editorconfig-checker#installation"
    check shellcheck           "https://github.com/koalaman/shellcheck#installing"
    check actionlint           "https://github.com/rhysd/actionlint/blob/main/docs/install.md"
    check zizmor               "uv tool install zizmor"
    check pinact               "https://github.com/suzuki-shunsuke/pinact#install"
    check hadolint             "https://github.com/hadolint/hadolint#install"
    check gitleaks             "https://github.com/gitleaks/gitleaks#installing"
    echo "Build:"
    check go                   "Go 1.27: https://go.dev/doc/install"
    check podman               "https://podman.io/docs/installation (or docker)"
    echo "Infrastructure:"
    check tofu                 "https://opentofu.org/docs/intro/install/"
    check tflint               "https://github.com/terraform-linters/tflint#installation"
    echo "Git settings:"
    if [ "$(git config --bool commit.gpgSign || echo false)" = true ]; then
      echo "  ok       commit.gpgSign"
    else
      echo "  MISSING  commit.gpgSign         git config commit.gpgSign true"
      missing=1
    fi
    exit "$missing"

# Install the git hooks (lefthook.yml)
[group('meta')]
hooks:
    lefthook install

# Every check on the whole repository, as CI runs them
[group('check')]
lint: lint-docs lint-workflows lint-scripts lint-go lint-containers lint-infra secrets

# Markdown, YAML, spelling and editorconfig
[group('check')]
lint-docs:
    scripts/with-tool.sh markdownlint-cli2 "**/*.md"
    scripts/with-tool.sh yamllint --strict .
    scripts/with-tool.sh typos
    scripts/with-tool.sh editorconfig-checker

# GitHub workflows: actionlint, zizmor, actions pinned to SHAs
[group('check')]
lint-workflows:
    #!/usr/bin/env bash
    set -euo pipefail
    [ -d .github/workflows ] || { echo "no workflows yet"; exit 0; }
    scripts/with-tool.sh actionlint
    scripts/with-tool.sh zizmor --offline --no-progress .github/workflows
    scripts/with-tool.sh pinact run --check

# Shell scripts
[group('check')]
lint-scripts:
    git ls-files -z '*.sh' | xargs -0 -r scripts/with-tool.sh shellcheck

# Go: gofmt, go vet, staticcheck, govulncheck and the tests
[group('check')]
lint-go:
    scripts/gofmt-check.sh
    go vet ./...
    go tool -modfile=tools/go.mod staticcheck ./...
    go tool -modfile=tools/go.mod govulncheck ./...
    go test ./...

# Containerfiles
[group('check')]
lint-containers:
    git ls-files -z '*Containerfile*' '*Dockerfile*' | xargs -0 -r scripts/with-tool.sh hadolint

# OpenTofu formatting
[group('check')]
lint-infra:
    #!/usr/bin/env bash
    set -euo pipefail
    [ -d infra ] || { echo "no infrastructure yet"; exit 0; }
    scripts/with-tool.sh tofu fmt -check -recursive infra

# Secrets in the history and the working tree
[group('check')]
secrets:
    scripts/with-tool.sh gitleaks git --redact --no-banner
    scripts/with-tool.sh gitleaks dir --redact --no-banner .

# Format the Go code
[group('dev')]
fmt:
    gofmt -w .

# Run the tests
[group('dev')]
test *args:
    go test {{ args }} ./...

# Build the image (hu-transit-mcp:dev)
[group('image')]
build:
    podman build -f Containerfile -t {{ image }} \
      --build-arg VERSION="$(git describe --always --dirty)" \
      --build-arg REVISION="$(git rev-parse HEAD)" .

# Run the image on localhost:8080 without sign-in and with a dummy key
[group('image')]
run: build
    podman run --rm -p 127.0.0.1:8080:8080 -e BKK_API_KEY=dummy -e AUTH_DISABLED=true {{ image }}

# Smoke test the image without sign-in: initialize, tools/list, a call that reaches FUTÁR
[group('image')]
smoke: build
    #!/usr/bin/env bash
    set -euo pipefail
    name=hu-transit-smoke-$$
    podman run -d --rm --name "$name" -p 127.0.0.1:18080:8080 \
      -e BKK_API_KEY=dummy -e AUTH_DISABLED=true {{ image }} >/dev/null
    trap 'podman stop -t 2 "$name" >/dev/null' EXIT
    scripts/wait-healthy.sh http://127.0.0.1:18080
    scripts/smoke.sh tools http://127.0.0.1:18080

# Smoke test the image with sign-in: the metadata and the 401 challenge (made-up Entra values)
[group('image')]
smoke-auth: build
    #!/usr/bin/env bash
    set -euo pipefail
    name=hu-transit-smoke-auth-$$
    resource=https://hu-transit.mcp.gergodrazsdik.com/mcp
    podman run -d --rm --name "$name" -p 127.0.0.1:18081:8080 -e BKK_API_KEY=dummy \
      -e MCP_RESOURCE_URL="$resource" \
      -e ENTRA_TENANT_ID=00000000-0000-0000-0000-000000000001 \
      -e ENTRA_CLIENT_ID=00000000-0000-0000-0000-000000000002 \
      -e ALLOWED_OIDS=00000000-0000-0000-0000-000000000003 \
      {{ image }} >/dev/null
    trap 'podman stop -t 2 "$name" >/dev/null' EXIT
    scripts/wait-healthy.sh http://127.0.0.1:18081
    scripts/smoke.sh auth http://127.0.0.1:18081 "$resource"

# SBOM and vulnerability scan of the image (fails on fixable high or critical)
[group('image')]
scan: build
    syft {{ image }} -o syft-json=artifacts/sbom.json -o table
    grype sbom:artifacts/sbom.json --only-fixed --fail-on high

# Time from container start to a healthy /healthz, five runs
[group('image')]
startup: build
    #!/usr/bin/env bash
    set -euo pipefail
    for i in 1 2 3 4 5; do
      name=hu-transit-startup-$$-$i
      start=$(date +%s%N)
      podman run -d --rm --name "$name" -p 127.0.0.1:18082:8080 -e BKK_API_KEY=dummy -e AUTH_DISABLED=true {{ image }} >/dev/null
      until curl -fsS -o /dev/null http://127.0.0.1:18082/healthz 2>/dev/null; do sleep 0.01; done
      echo "run $i: $(( ($(date +%s%N) - start) / 1000000 )) ms (podman run included)"
      podman stop -t 2 "$name" >/dev/null
    done
