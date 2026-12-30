# Requires just 1.23.0 or later.
import 'just/loader.just'

# List available recipes
default:
    @just --list

# Start Steam and Gamescope in a QEMU window
play:
    nix run .#play
