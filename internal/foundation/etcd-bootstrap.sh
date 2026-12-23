#!/usr/bin/env bash
set -euo pipefail
umask 077

workdir="$(mktemp -d)"
trap 'rm -f "$workdir/talosconfig" "$workdir/talosctl" "$workdir/marker"; rmdir "$workdir"' EXIT

printf '%s' "$TALOS_CONFIG" > "$workdir/talosconfig"
unset TALOS_CONFIG
export TALOSCONFIG="$workdir/talosconfig"

exists="$(az storage blob exists --auth-mode login \
  --account-name "$BOOTSTRAP_STORAGE_ACCOUNT" --container-name "$BOOTSTRAP_CONTAINER" \
  --name "$BOOTSTRAP_PREFIX/succeeded" --query exists --output tsv)"
case "$exists" in
  true) exit 0 ;;
  false) ;;
  *) echo "Unable to determine bootstrap state" >&2; exit 1 ;;
esac

curl --fail --silent --show-error --location --proto '=https' --proto-redir '=https' \
  --max-time 180 --max-filesize 209715200 \
  "https://${TALOS_IMAGE_STORAGE_ACCOUNT}.blob.core.windows.net/talos-images/${TALOSCTL_BLOB}" \
  --output "$workdir/talosctl"
checksum="$(sha256sum "$workdir/talosctl")"
if [[ "${checksum%% *}" != "$TALOSCTL_SHA256" ]]; then
  echo "Talos client checksum mismatch" >&2
  exit 1
fi
chmod 700 "$workdir/talosctl"

ready=false
for ((attempt=0; attempt<120; attempt++)); do
  if timeout 5 "$workdir/talosctl" --endpoints "$CONTROL_PLANE_IP" --nodes "$CONTROL_PLANE_IP" version --short >/dev/null 2>&1; then
    ready=true
    break
  fi
  sleep 5
done
if [[ "$ready" != true ]]; then
  echo "Talos API did not become ready; bootstrap was not attempted" >&2
  exit 1
fi

if timeout 10 "$workdir/talosctl" --endpoints "$CONTROL_PLANE_IP" --nodes "$CONTROL_PLANE_IP" etcd members >/dev/null 2>&1; then
  echo "An etcd cluster is already responding; refusing to bootstrap" >&2
  exit 1
fi

printf 'bootstrap attempted\n' > "$workdir/marker"
if ! az storage blob upload --auth-mode login --only-show-errors --output none \
  --account-name "$BOOTSTRAP_STORAGE_ACCOUNT" --container-name "$BOOTSTRAP_CONTAINER" \
  --name "$BOOTSTRAP_PREFIX/attempted" --file "$workdir/marker" --if-none-match '*'; then
  echo "Bootstrap attempt already recorded or storage unavailable; inspect state before retrying" >&2
  exit 1
fi

if ! "$workdir/talosctl" --endpoints "$CONTROL_PLANE_IP" --nodes "$CONTROL_PLANE_IP" bootstrap; then
  echo "Bootstrap outcome is uncertain; inspect the cluster and marker before recovery" >&2
  exit 1
fi

printf 'bootstrap succeeded\n' > "$workdir/marker"
if ! az storage blob upload --auth-mode login --only-show-errors --output none \
  --account-name "$BOOTSTRAP_STORAGE_ACCOUNT" --container-name "$BOOTSTRAP_CONTAINER" \
  --name "$BOOTSTRAP_PREFIX/succeeded" --file "$workdir/marker" --if-none-match '*'; then
  echo "Bootstrap succeeded but its completion marker could not be recorded; inspect before recovery" >&2
  exit 1
fi
