# hu-transit-mcp-remote task runner. `just` lists the recipes.

set shell := ["bash", "-euo", "pipefail", "-c"]

export GOTOOLCHAIN := "local"

image := "localhost/hu-transit-mcp:dev"

# Personal recipes (gitignored), such as `just claude`
import? 'local.just'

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

# Every check on the whole repository
[group('check')]
lint: lint-core lint-infra

# Everything but the infrastructure checks (the lint workflow)
[group('check')]
lint-core: lint-docs lint-workflows lint-scripts lint-go lint-containers lint-plugin secrets

# Markdown, YAML, spelling and editorconfig
[group('check')]
lint-docs:
    git ls-files -z '*.md' | xargs -0 scripts/with-tool.sh markdownlint-cli2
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
    scripts/with-tool.sh zizmor --offline --no-progress .github/workflows .github/actions
    scripts/with-tool.sh pinact run --check

# Shell scripts
[group('check')]
lint-scripts:
    git ls-files -z '*.sh' | xargs -0 -r scripts/with-tool.sh shellcheck

# The marketplace and plugin: scripts/check-plugin.sh, and `claude plugin validate` where Claude Code is installed
[group('check')]
lint-plugin:
    #!/usr/bin/env bash
    set -euo pipefail
    scripts/check-plugin.sh
    if command -v claude >/dev/null; then
      claude plugin validate . | tail -1
    else
      echo "claude not installed: skipped claude plugin validate"
    fi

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

# OpenTofu: fmt, validate (each root, without a backend), TFLint and Checkov (the infra-static workflow)
[group('check')]
lint-infra:
    #!/usr/bin/env bash
    set -euo pipefail
    scripts/with-tool.sh tofu fmt -check -recursive infra
    for root in infra/*/; do
      echo "validate: $root"
      scripts/with-tool.sh tofu -chdir="$root" init -backend=false -input=false -lockfile=readonly >/dev/null
      scripts/with-tool.sh tofu -chdir="$root" validate -no-color
    done
    scripts/with-tool.sh tflint --init --config "$PWD/.tflint.hcl"
    scripts/with-tool.sh tflint --recursive --config "$PWD/.tflint.hcl"
    scripts/with-tool.sh checkov --config-file .checkov.yaml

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

# Shell for the bootstrap recipes, run in infra/bootstrap: does the state Key Vault exist (its name
# resolves)? Without getent, a name_suffix or working DNS it can't tell, and answers yes.
_state_vault_check := 'suffix=$(sed -n "s/^[[:space:]]*name_suffix[[:space:]]*=[[:space:]]*\"\([a-z0-9]*\)\".*/\1/p" bootstrap.auto.tfvars 2>/dev/null || true); state_exists() { [ -z "$suffix" ] || ! command -v getent >/dev/null || ! getent hosts login.microsoftonline.com >/dev/null || getent hosts "kv-hutransit-tf-$suffix.vault.azure.net" >/dev/null; }'

# First bootstrap run only: local, unencrypted state until `just bootstrap-migrate` (maintainer; infra/bootstrap/README.md)
[group('bootstrap')]
bootstrap-first-run:
    #!/usr/bin/env bash
    set -euo pipefail
    cd infra/bootstrap
    if [ -f first_run_override.tf ]; then
      echo "bootstrap: the first run is already set up"
      exit 0
    fi
    if grep -qs '"azurerm"' .terraform/terraform.tfstate; then
      {{ _state_vault_check }}
      if state_exists; then
        echo "error: this checkout already uses the remote state, so the first run is over" >&2
        exit 1
      fi
      # A plan tried the remote state before it existed: forget that backend (not state).
      rm .terraform/terraform.tfstate
    fi
    cat > first_run_override.tf <<'EOF'
    # Written by `just bootstrap-first-run`; removed by `just bootstrap-migrate`.
    # The first run can't use the storage account and Key Vault it creates.
    terraform {
      backend "local" {}
      encryption {
        method "unencrypted" "first_run" {}
        state {
          method = method.unencrypted.first_run
        }
        plan {
          method = method.unencrypted.first_run
        }
      }
    }
    EOF
    echo "bootstrap: first run, with local unencrypted state. Next: just bootstrap-apply, then just bootstrap-migrate."

# Plan the bootstrap (maintainer; needs `az login` and a GitHub token)
[group('bootstrap')]
bootstrap-plan: (_bootstrap "plan")

# Apply the bootstrap after showing the plan (maintainer only, never agents)
[group('bootstrap')]
bootstrap-apply: (_bootstrap "apply")

# Move the bootstrap's state from the first run into the storage account, encrypted (maintainer only, never agents)
[group('bootstrap')]
bootstrap-migrate:
    #!/usr/bin/env bash
    set -euo pipefail
    cd infra/bootstrap
    if [ ! -f first_run_override.tf ] || [ ! -s terraform.tfstate ]; then
      echo "error: nothing to migrate; run just bootstrap-first-run and just bootstrap-apply first" >&2
      exit 1
    fi
    if [ -z "${GITHUB_TOKEN:-}" ]; then GITHUB_TOKEN=$(gh auth token); export GITHUB_TOKEN; fi
    tmp=$(mktemp -d)
    restore() {
      rm -f migrate_override.tf
      if [ -f "$tmp/first_run_override.tf" ]; then mv "$tmp/first_run_override.tf" .; fi
      rm -rf "$tmp"
    }
    trap restore EXIT
    mv first_run_override.tf "$tmp/"
    # Read the unencrypted local state once; everything written is encrypted.
    cat > migrate_override.tf <<'EOF'
    terraform {
      encryption {
        method "unencrypted" "migrate" {}
        state {
          method = method.aes_gcm.state
          fallback {
            method = method.unencrypted.migrate
          }
        }
      }
    }
    EOF
    tofu init -lockfile=readonly -migrate-state
    rm -f migrate_override.tf "$tmp/first_run_override.tf"
    tofu plan -input=false
    echo "bootstrap: state migrated. If the plan above shows no changes, delete the local plaintext copies:"
    echo "  rm infra/bootstrap/terraform.tfstate infra/bootstrap/terraform.tfstate.backup"

[private]
_bootstrap command:
    #!/usr/bin/env bash
    set -euo pipefail
    cd infra/bootstrap
    if [ ! -f bootstrap.auto.tfvars ]; then
      echo "error: copy infra/bootstrap/bootstrap.auto.tfvars.example to bootstrap.auto.tfvars and fill it in" >&2
      exit 1
    fi
    if [ -f first_run_override.tf ]; then
      echo "bootstrap: first run (local, unencrypted state)"
    else
      {{ _state_vault_check }}
      if ! state_exists; then
        echo "error: the state Key Vault kv-hutransit-tf-$suffix isn't there. On a first run, run just bootstrap-first-run first." >&2
        exit 1
      fi
      echo "bootstrap: remote state (encrypted)"
    fi
    if [ -z "${GITHUB_TOKEN:-}" ]; then GITHUB_TOKEN=$(gh auth token); export GITHUB_TOKEN; fi
    tofu init -input=false -lockfile=readonly
    tofu {{ command }} -input=false

# Store the BKK key from pass in the app's Key Vault as a new version, then restart (maintainer; needs `az login`)
[group('maintainer')]
bkk-key entry="bkk/futar-api-key":
    #!/usr/bin/env bash
    set -euo pipefail
    vault=$(az keyvault list --resource-group rg-hutransit-prod --query "[0].name" --output tsv)
    if [ -z "$vault" ]; then
      echo "error: no Key Vault in rg-hutransit-prod yet: infra-apply creates it" >&2
      exit 1
    fi
    # Straight from pass to the vault, never on a command line; pass adds a newline, the key has none.
    pass show "{{ entry }}" | head -n 1 | tr -d '\n' |
      az keyvault secret set --vault-name "$vault" --name bkk-api-key --file /dev/stdin \
        --encoding utf-8 --content-type text/plain --only-show-errors --output none
    echo "Stored {{ entry }} as a new version of bkk-api-key in $vault."
    just restart

# Restart the app's revision, so it reads its Key Vault secret again (maintainer; needs `az login`)
[group('maintainer')]
restart:
    #!/usr/bin/env bash
    set -euo pipefail
    revision=$(az containerapp show --resource-group rg-hutransit-prod --name ca-hutransit --query properties.latestRevisionName --output tsv)
    az containerapp revision restart --resource-group rg-hutransit-prod --name ca-hutransit --revision "$revision" --only-show-errors --output none
    echo "Restarted $revision."

# Print Claude's OAuth client ID (the hu-transit-mcp-claude registration), for the connector's custom OAuth settings (maintainer; needs `az login`)
[group('maintainer')]
client-id:
    @az ad app list --display-name hu-transit-mcp-claude --query "[0].appId" --output tsv

# Kill switch: deactivate the app's revisions, so nothing serves or wakes; ingress, allowlist and domain stay (maintainer; needs `az login`)
[group('maintainer')]
disable:
    #!/usr/bin/env bash
    set -euo pipefail
    revisions=$(az containerapp revision list --resource-group rg-hutransit-prod --name ca-hutransit \
      --query "[?properties.active].name" --output tsv)
    for revision in $revisions; do
      az containerapp revision deactivate --resource-group rg-hutransit-prod --name ca-hutransit \
        --revision "$revision" --only-show-errors --output none
      echo "Deactivated $revision."
    done
    echo "The app is off. A deploy or an infra-apply that changes the app starts a new, active revision; just enable turns it back on."

# Undo the kill switch: activate the latest revision (maintainer; needs `az login`)
[group('maintainer')]
enable:
    #!/usr/bin/env bash
    set -euo pipefail
    revision=$(az containerapp show --resource-group rg-hutransit-prod --name ca-hutransit \
      --query properties.latestRevisionName --output tsv)
    az containerapp revision activate --resource-group rg-hutransit-prod --name ca-hutransit \
      --revision "$revision" --only-show-errors --output none
    echo "Activated $revision."

# Print the app's generated hostname (maintainer; needs `az login`)
[group('maintainer')]
url:
    @echo "https://$(az containerapp show --resource-group rg-hutransit-prod --name ca-hutransit --query properties.configuration.ingress.fqdn --output tsv)"

# Let this machine's public IP through the allowlist, for testing (maintainer; drift until `just deny-my-ip` or the next infra-apply)
[group('maintainer')]
allow-my-ip:
    #!/usr/bin/env bash
    set -euo pipefail
    ip=$(dig +short myip.opendns.com @resolver1.opendns.com)
    [[ $ip =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "error: couldn't find this machine's public IPv4 address" >&2; exit 1; }
    az containerapp ingress access-restriction set --resource-group rg-hutransit-prod --name ca-hutransit \
      --rule-name maintainer --ip-address "$ip/32" --action Allow \
      --description "Maintainer testing (just allow-my-ip)" --only-show-errors --output none
    echo "Allowed $ip. Remove it with just deny-my-ip when done."

# Remove the rule `just allow-my-ip` added (maintainer)
[group('maintainer')]
deny-my-ip:
    az containerapp ingress access-restriction remove --resource-group rg-hutransit-prod --name ca-hutransit \
      --rule-name maintainer --only-show-errors --output none
    @echo "Removed the maintainer rule."

# Apply the merge settings and the rulesets in .github/rulesets/ (maintainer; needs a repo admin gh login)
[group('maintainer')]
github-settings repo="gergodrazsdik/hu-transit-mcp-remote":
    scripts/github-settings.sh {{ repo }}

# Read the merge settings and rulesets back and report differences
[group('maintainer')]
github-settings-check repo="gergodrazsdik/hu-transit-mcp-remote":
    scripts/github-settings.sh --check {{ repo }}

# Zip plugins/hu-transit into dist/ for claude.ai's Upload plugin (as the plugin-release workflow does)
[group('dev')]
plugin-zip:
    #!/usr/bin/env bash
    set -euo pipefail
    scripts/check-plugin.sh
    version=$(jq -r .version plugins/hu-transit/.claude-plugin/plugin.json)
    mkdir -p dist
    zip="$PWD/dist/hu-transit-$version.zip"
    rm -f "$zip"
    (cd plugins && zip -r -X -q "$zip" hu-transit)
    echo "$zip"

# Tag the plugin's version (plugins/hu-transit/.claude-plugin/plugin.json) on main and push the tag: the plugin-release workflow attaches the zip (maintainer; signs the tag)
[group('maintainer')]
release:
    #!/usr/bin/env bash
    set -euo pipefail
    version=$(jq -r .version plugins/hu-transit/.claude-plugin/plugin.json)
    tag="plugin-v$version"
    if [ "$(git branch --show-current)" != main ]; then
      echo "error: switch to main first" >&2
      exit 1
    fi
    if [ -n "$(git status --porcelain)" ]; then
      echo "error: the working tree has changes" >&2
      exit 1
    fi
    git fetch --quiet origin main --tags
    if [ "$(git rev-parse HEAD)" != "$(git rev-parse origin/main)" ]; then
      echo "error: main isn't at origin/main; pull first" >&2
      exit 1
    fi
    if git rev-parse --quiet --verify "refs/tags/$tag" >/dev/null; then
      echo "error: $tag exists; raise the version in plugin.json (in a pull request) first" >&2
      exit 1
    fi
    scripts/check-plugin.sh
    git tag -s "$tag" -m "Plugin $version"
    git push origin "$tag"
    echo "Pushed $tag: the plugin-release workflow attaches the zip to its release."
