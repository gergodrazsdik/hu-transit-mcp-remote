#!/usr/bin/env bash
# Deploy an image to the Container App and wait until its revision is healthy.
# Usage: scripts/deploy-app.sh <image@sha256:digest>
#
# Runs in CI after `azure/login` with the apply identity. Points the Container App (created by
# infra/app) at the image, and waits until the new revision has all the traffic and Container Apps
# reports it healthy (its probes call /healthz). It can't call the app itself: GitHub's runners
# aren't on the IP allowlist. If infra-apply hasn't created the app yet, it warns; the next deploy
# (or a re-run) picks the image up. A GHCR image that can't be pulled without credentials (a
# private package) fails before anything changes.
set -euo pipefail

if [ "$#" -ne 1 ]; then
  echo "usage: $0 <image@sha256:digest>" >&2
  exit 2
fi
image=$1
case $image in
  *@sha256:*) ;;
  *)
    echo "deploy-app: give the image by digest (…@sha256:…), not by tag" >&2
    exit 2
    ;;
esac
group=rg-hutransit-prod
app=ca-hutransit

az extension add --name containerapp --upgrade --only-show-errors >/dev/null

if ! az containerapp show --resource-group "$group" --name "$app" --query name --output tsv >/dev/null 2>&1; then
  echo "::warning::$app doesn't exist yet: infra-apply creates it. Re-run this deploy afterwards."
  exit 0
fi

# Container Apps pulls without credentials, so a private package fails the revision with a bare
# UNAUTHORIZED. GitHub creates a new package as private.
repo=${image#ghcr.io/}
repo=${repo%@*}
token=$(curl -fsS "https://ghcr.io/token?scope=repository:$repo:pull" 2>/dev/null | jq -r '.token // empty') || token=
status=$(curl -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $token" \
  -H 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json' \
  "https://ghcr.io/v2/$repo/manifests/${image#*@}") || status=000
case $status in
  200) ;;
  401 | 403)
    echo "::error::The package ghcr.io/$repo is private, and Container Apps pulls without credentials. Make it public (Packages, hu-transit-mcp, Package settings), then re-run this job."
    exit 1
    ;;
  *) echo "::warning::Couldn't check that $image can be pulled without credentials (HTTP $status); deploying anyway." ;;
esac

echo "deploy-app: updating $app"
az containerapp update --resource-group "$group" --name "$app" --image "$image" --only-show-errors --output none

revision=$(az containerapp show --resource-group "$group" --name "$app" \
  --query properties.latestRevisionName --output tsv)
running=$(az containerapp revision show --resource-group "$group" --name "$app" --revision "$revision" \
  --query 'properties.template.containers[0].image' --output tsv)
if [ "$running" != "$image" ]; then
  echo "deploy-app: the latest revision runs $running, not $image" >&2
  exit 1
fi

# Single revision mode keeps the old revision serving until the new one is ready. A scaled-to-zero
# app may report the new revision as provisioned but not running until a request arrives:
# provisioned, healthy (or scaled to zero after its startup probes passed) and all the traffic is
# the success line.
state=""
for attempt in $(seq 1 30); do
  state=$(az containerapp revision show --resource-group "$group" --name "$app" --revision "$revision" \
    --query properties --output json |
    jq -r '[.provisioningState // "-", .healthState // "-", .runningState // "-", (.trafficWeight // 0 | tostring)] | join(" ")')
  read -r provisioning health running_state traffic <<<"$state"
  if [ "$provisioning" = Failed ] || [ "$running_state" = Failed ] || [ "$health" = Unhealthy ]; then
    echo "deploy-app: the new revision $revision failed (provisioning, health, running state, traffic: $state)" >&2
    exit 1
  fi
  if [ "$provisioning" = Provisioned ] && [ "$traffic" = 100 ] &&
    { [ "$health" = Healthy ] || [ "$running_state" = ScaledToZero ]; }; then
    echo "deploy-app: $revision has the traffic ($state, try $attempt)"
    echo "Deployed \`$image\` as $revision."
    exit 0
  fi
  sleep 10
done

echo "deploy-app: $revision wasn't ready within 5 minutes (provisioning, health, running state, traffic: $state)" >&2
exit 1
