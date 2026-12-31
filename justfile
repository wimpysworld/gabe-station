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
