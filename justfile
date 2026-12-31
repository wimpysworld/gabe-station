# Requires just 1.23.0 or later.
import 'just/loader.just'

# List available recipes
default:
    @just --list

# Start Steam and Gamescope in a QEMU window
play:
    nix run .#play

# Render the Control Centre with synthetic data on a private X display
control-gallery name:
    @nix shell --inputs-from . nixpkgs#xvfb-run --command xvfb-run --auto-display \
        env -u WAYLAND_DISPLAY LIBGL_ALWAYS_SOFTWARE=1 GUIGUI_DEBUG=devicescale=1 \
        DBUS_SYSTEM_BUS_ADDRESS=unix:path=/dev/null DBUS_SESSION_BUS_ADDRESS=unix:path=/dev/null \
        GABE_GALLERY={{quote(name)}} go test -count=1 -tags gallery -run '^TestControlGallery$' -v ./cmd/gabe-control

# Validate and list proposed Cloudflare resources offline
cloudflare-plan:
    #!/usr/bin/env bash
    set -euo pipefail
    providers=$(realpath "${TF_PLUGIN_CACHE_DIR:?Set TF_PLUGIN_CACHE_DIR to the local provider mirror}")
    work=$(mktemp -d)
    trap 'rm -rf "$work"' EXIT
    cp cloudflare/tofu/*.tf "$work/"
    cd "$work"
    offline=(env -i PATH="$PATH" HOME="$PWD" tofu)
    "${offline[@]}" fmt -check
    "${offline[@]}" init -backend=false -input=false -plugin-dir="$providers" >/dev/null
    "${offline[@]}" validate
    awk '/^resource /,/^}/' *.tf

# Cloudflare changes are not enabled
cloudflare-apply:
    @echo 'Deployment disabled. Use just cloudflare-plan for local validation.' >&2; exit 1
