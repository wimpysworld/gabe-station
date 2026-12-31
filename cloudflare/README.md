# Private release distribution

[OpenTofu](tofu/r2.tf) describes one private R2 bucket. Nothing is deployed. To check the configuration offline, use OpenTofu 1.10 or later and a local provider mirror containing `registry.opentofu.org/cloudflare/cloudflare` 5.29.0. From the checkout root:

```sh
TF_PLUGIN_CACHE_DIR=/path/to/.terraform/providers just cloudflare-plan
```

The recipe checks formatting, validates a temporary copy against the local provider and prints the resource. It does not run a live plan, read state or need credentials. `just cloudflare-apply` refuses to run.

## Map a verified release

Use [`layout()`](../release/stage.py) for each `vm` or `bc250` release. Keep `development`, `testing` and `stable` separate. For example, the [BC-250 rehearsal](../docs/rehearsal.md#identify-the-candidate) maps to:

| Destination | Contents |
| --- | --- |
| GitHub release tag `bc250-development-0.1.0` | The five files in `github/bc250-development-0.1.0/` as individual assets: `index.json`, `audit.json`, `public.gpg`, `SHA256SUMS` and `SHA256SUMS.gpg` |
| R2 prefix `bc250/development/0.1.0/` | Every path in the signed index's `files` map, removing only the leading `r2/`. The feed checksums cover `gabe-station-bc250-development_0.1.0.efi` and `gabe-station-bc250-development_0.1.0.store`. The index also covers the feed checksums, their signature and both compressed images. |
| R2 prefix `bc250/development/0.1.0/metadata/` | Byte-for-byte copies of the five GitHub assets. These checksums cover the index, audit and public export, not the update pair. |

[GitHub requires each asset to be smaller than 2 GiB](https://docs.github.com/en/repositories/releasing-projects-on-github/about-releases#storage-and-bandwidth-quotas). Both rehearsal images exceed that limit. [R2 allows](https://developers.cloudflare.com/r2/platform/limits/#footnotes) 5,363,466,240 bytes per upload part or single upload and 5,492,189,429,760 bytes per object. The 2,960,539,566-byte `disk.raw.zst` fits one request. The 5,944,129,837-byte `installer.raw.zst` needs [multipart upload](https://developers.cloudflare.com/r2/objects/upload-objects/#multipart-upload-details), still as one object. Check each new build against its own signed sizes and SHA-256 hashes, not multipart ETags.

## Resolve the current feed

Use the full feed URL ending in `/<board>/<channel>/current` when building the image. R2 cannot follow the mirror's symlink. Store one ASCII version followed by LF at the key `<board>/<channel>/current`. Replace this object last, only after reading back and verifying the immutable version and GitHub assets against independent trust.

The HTTP host must read the pointer once per request and serve the matching versioned bytes directly. For example, when `bc250/development/current` contains `0.1.0`, `current/metadata/index.json` selects `0.1.0/metadata/index.json` under that channel. Do not redirect (the notes client does not follow redirects) or [cache the pointer or current responses](https://developers.cloudflare.com/r2/reference/consistency/). Only serve known release paths. A switch between requests can interrupt a check. Retry against the new offer.

To withdraw an offer, remove only its pointer. If the pointer is missing or invalid, serve no offer. Never fall back to a previous version or list the bucket to select one. Keep the signed objects for inspection. A correction needs a newer signed version.

### Walk the paths locally

After [verification](../docs/updates.md#rehearse-a-private-release), set `mirror` to the verified mirror directory. Run this from the checkout root with the board, channel and version you verified. It creates a temporary text pointer, not a symlink, and uses the mirror's versioned files as the bucket contents.

```sh
python3 -B - "$mirror" vm development 1 <<'PY'
import json
import sys
from pathlib import Path
from tempfile import TemporaryDirectory
from release.stage import check_assets, layout, record

mirror = Path(sys.argv[1])
board, channel, version = sys.argv[2:]
feed, assets, _ = layout(dict(board=board, channel=channel, version=version))
current = feed.parent.relative_to("r2") / "current"
with TemporaryDirectory() as directory:
    pointer = Path(directory) / current
    pointer.parent.mkdir(parents=True)
    pointer.write_text(version + "\n", encoding="ascii")
    selected = pointer.read_text(encoding="ascii").removesuffix("\n")

prefix = current.with_name(selected)
metadata = mirror / "r2" / prefix / "metadata"
check_assets(mirror / assets, metadata)
for asset in sorted(metadata.iterdir()):
    name = Path("metadata") / asset.name
    print("GitHub", assets.name, asset.name, "=", current / name, "->", prefix / name, asset.stat().st_size)
index = json.loads((metadata / "index.json").read_bytes())
for path, expected in index["files"].items():
    name = Path(path).relative_to(feed)
    key = prefix / name
    if record(mirror / "r2" / key) != expected or expected["size"] > 5492189429760:
        raise SystemExit(f"Invalid R2 object: {key}")
    mode = "multipart" if expected["size"] > 5363466240 else "single"
    print(current / name, "->", key, expected["size"], mode)
PY
```

## Before deployment

The operator must confirm the account and bucket name, the repository's own state key in the shared backend and the ownership entry in `nix-config/cloudflare/README.md`. Choose a host for the resolver, the HTTPS feed URL and the independently trusted signing key before building for publication. Hardware acceptance, [redistribution clearance](../docs/updates.md#what-blocks-redistribution) and explicit approval are still required.
