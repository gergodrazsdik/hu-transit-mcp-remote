# hu-transit-mcp-remote task runner. `just` lists the recipes.

set shell := ["bash", "-euo", "pipefail", "-c"]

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

# Go: gofmt and go vet
[group('check')]
lint-go:
    #!/usr/bin/env bash
    set -euo pipefail
    [ -f go.mod ] || { echo "no Go module yet"; exit 0; }
    scripts/gofmt-check.sh
    go vet ./...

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
    #!/usr/bin/env bash
    set -euo pipefail
    [ -f go.mod ] || { echo "no Go module yet"; exit 0; }
    gofmt -w .
