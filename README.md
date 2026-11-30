# Firmirror

A firmware mirroring tool that creates [LVFS](https://fwupd.org/)-compatible repositories by fetching and converting firmware from hardware vendors (Dell, HPE and Lenovo (beta)).

## Overview

Firmirror automates the process of:

- Fetching firmware catalogs from vendor sources (Dell DSU, HPE SDR, Lenovo)
- Downloading firmware packages
- Converting vendor-specific formats to LVFS/fwupd AppStream metadata
- Building CAB packages compatible with fwupd
- Maintaining an LVFS-compatible metadata index with incremental updates
- Signing metadata using JCAT format with X.509 certificates

This allows you to host your own firmware mirror that `fwupd` clients can consume, without depending on the vendor's LVFS remote.

## Features

- **Multi-vendor Support**: Dell (DSU catalog), HPE (SDR repositories) and Lenovo (ThinkSystem XCC and UEFI, beta: not formally tested)
- **Incremental Processing**: Tracks already-processed firmware to avoid re-downloading and re-processing on subsequent runs
- **Concurrent Downloads**: Configurable concurrency for downloading and processing firmware entries
- **Pluggable Storage**: Local filesystem or S3 (including S3-compatible services like MinIO)
- **Metadata Signing**: JCAT signatures with SHA256 checksums and optional PKCS#7 X.509 signatures
- **Daemon**: a process that keeps the metadata published, and publishes it again when the rollout rings change
- **Helm Chart**: Kubernetes CronJob or daemon deployment with S3/local storage support

## Prerequisites

- Go 1.26+
- `fwupdtool` (for building CAB packages)
- `jcat-tool` (for creating JCAT signature files)

On Debian/Ubuntu:

```bash
sudo apt install fwupd jcat
```

Downloads, and the reads of the rollout rings, honour `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY`: list a mirror on the local network in `NO_PROXY`.

## Installation

### From Source

```bash
go build -o firmirror ./cmd
```

### Docker

A multi-stage Dockerfile is included. The resulting image contains the `firmirror` binary, `fwupdtool`, and `jcat-tool`.

```bash
docker build -t firmirror .
```

Pre-built images are published to `ghcr.io/premday/firmirror` via CI.

## Usage

### Basic Commands

```bash
# Mirror Dell firmware for specific machine types
./firmirror refresh --output-dir=/output/dir \
  --dell.enable \
  --dell.machines-id=0C60 \
  --dell.machines-id=0C61

# Mirror Dell firmware (all, no filter)
./firmirror refresh --output-dir=/output/dir \
  --dell.enable

# Mirror HPE firmware for specific generations
./firmirror refresh --output-dir=/output/dir \
  --hpe.enable \
  --hpe.gens=gen10,gen11

# Mirror Lenovo firmware for specific machine types (at least one is required)
./firmirror refresh --output-dir=/output/dir \
  --lenovo.enable \
  --lenovo.machine-types=7D2X \
  --lenovo.machine-types=7D2Y

# Mirror two vendors
./firmirror refresh --output-dir=/output/dir \
  --dell.enable \
  --dell.machines-id=0C60 \
  --hpe.enable \
  --hpe.gens=gen10

# With metadata signing
./firmirror refresh --output-dir=/output/dir \
  --hpe.enable \
  --hpe.gens=gen10,gen11,gen12 \
  --sign.certificate=cert.pem \
  --sign.private-key=key.pem

# Using S3 storage instead of local filesystem
./firmirror refresh \
  --s3.enable \
  --s3.bucket=my-firmware-bucket \
  --s3.prefix=firmirror \
  --s3.region=us-east-1 \
  --hpe.enable \
  --hpe.gens=gen11
```

### CLI Flags

| Flag | Description | Default |
|------|-------------|---------|
| `--output-dir` | Output directory for the LVFS repository (local storage only) | (required) |
| `--firmware-base-url` | Public URL the output is served from (the remote's `FirmwareBaseURI`). Packages are then named by absolute URL in the metadata | `""` (bare file names) |
| `--concurrency` | Max concurrent firmware downloads per vendor | `8` |
| **Dell** | | |
| `--dell.enable` | Enable Dell firmware mirroring | `false` |
| `--dell.machines-id` | Machine System IDs to filter (4-char hex, e.g. `0C60`). Can be specified multiple times. Omit to include all firmware | (optional) |
| `--dell.base-url` | Copy of `https://dl.dell.com` to read from: an HTTP(S) URL, a `file://` URL, or a directory | (the site itself) |
| **HPE** | | |
| `--hpe.enable` | Enable HPE firmware mirroring | `false` |
| `--hpe.gens` | Generations to fetch (`gen8`–`gen12`) | `gen8,gen9,gen10,gen11,gen12` |
| `--hpe.base-url` | Copy of `https://downloads.linux.hpe.com/SDR/repo` to read from: an HTTP(S) URL, a `file://` URL, or a directory | (the SDR repository itself) |
| **Lenovo (beta)** | | |
| `--lenovo.enable` | Enable Lenovo firmware mirroring | `false` |
| `--lenovo.machine-types` | Machine types to fetch (4 characters, e.g. `7D2X`). Can be specified multiple times. Required when Lenovo is enabled | (required) |
| `--lenovo.catalog-url` | Catalog service to ask for the packages of a machine type | (the one Lenovo's own tools use) |
| **S3 Storage** | | |
| `--s3.enable` | Use S3 storage backend instead of local filesystem | `false` |
| `--s3.cleanup` | Replace rebuilt releases in metadata and delete unreferenced CAB packages from S3 after a successful metadata save | `false` |
| `--s3.bucket` | S3 bucket name | (required if S3 enabled) |
| `--s3.prefix` | Optional prefix for all S3 keys | `""` |
| `--s3.region` | AWS region | `us-east-1` |
| `--s3.endpoint` | Custom S3 endpoint URL (for MinIO, etc.) | `""` |
| **Signing** | | |
| `--sign.certificate` | Path to X.509 certificate (.pem or .crt) | `""` |
| `--sign.private-key` | Path to private key (.pem or .key) | `""` |
| **Rollout rings** | | |
| `--bkc.file` | Rollout rings file: a path or HTTP(S) URL. Releases are tagged from it; without it no ring tags are published. `bkc promote` needs a path | (no ring) |
| `--bkc.allow-http` | Allow plain HTTP for the rings file and `bkc promote --metadata` | `false` |
| `--bkc.rings` | Rings of a file created by `bkc promote`, in promotion order | `dev,beta,preview,stable` |
| **Daemon** | | |
| `--daemon.refresh-interval` | Time from the end of a refresh to the next. The startup refresh counts as the first | `24h` |
| `--daemon.bkc-poll-interval` | How often a `--bkc.file` URL is polled for changes | `15m` |
| `--daemon.retry-interval` | Delay before retrying a failed or partial refresh, or a failed regeneration. Doubles on each failure, up to the refresh interval | `15m` |
| `--daemon.refresh-timeout` | Stops a refresh after this time and publishes what it mirrored. The first refresh mirrors everything. `0` disables | `12h` |
| `--daemon.regen-timeout` | Stops a regeneration after this time and retries it. `0` disables | `1h` |
| `--daemon.metrics-address` | Address for `/metrics` and `/healthz`. Empty disables | `:9090` |

### Commands

| Command | Description |
|---------|-------------|
| `refresh` | Mirror the enabled vendors and publish the metadata |
| `regen-metadata` | Republish the stored metadata with the current rollout rings and signing keys, even if unchanged |
| `daemon` | Run continuously: refresh at startup and on a schedule, republish when `--bkc.file` changes, serve Prometheus metrics. See [Daemon](#daemon) |
| `bkc status [--ring R]` | Show which version each ring serves per component, from `--bkc.file` |
| `bkc promote <ring>` | Move a ring on in `--bkc.file`, creating it if needed. Publishes nothing |

### Output Structure

```
/output/dir/
├── <sha256>-firmware1.bin.cab    # CAB packages (prefixed with SHA256 hash)
├── <sha256>-firmware2.bin.cab
├── metadata.xml.zst              # Compressed LVFS metadata
└── metadata.xml.zst.jcat         # JCAT signature/checksum file
```

The `metadata.xml.zst` file contains the AppStream component metadata that `fwupd` uses to discover available firmware. The `.jcat` file provides integrity verification and optional signatures.

### Configuring the fwupd remote

Point a remote at the published directory in `/etc/fwupd/remotes.d/firmirror.conf`:

```ini
[fwupd Remote]
Enabled=true
MetadataURI=https://mirror.example.com/fwupd/metadata.xml.zst
FirmwareBaseURI=https://mirror.example.com/fwupd/
```

A remote that sets `FirmwareBaseURI` needs `--firmware-base-url=https://mirror.example.com/fwupd/` on
`firmirror refresh`. Without it the metadata holds bare file names, and fwupd fails the update with
`failed to parse url '<sha256>-<file>.cab'`. A remote without `FirmwareBaseURI` resolves the bare names
next to `MetadataURI` and needs no flag. Changing the flag rewrites the stored locations on the next run.

### Rollout rings

fwupd hosts name tags in `HostBkc`, and `fwupdmgr sync` moves each device to the release with a matching tag
(downgrading if needed). Firmirror uses this for rollout rings (`dev`, `beta`, `preview`, `stable`): each ring
is a tag (`firmirror-<ring>`), and one metadata document serves all rings. A host joins a ring in
`/etc/fwupd/fwupd.conf`:

```ini
[fwupd]
HostBkc=firmirror-stable
```

then runs `fwupdmgr refresh && fwupdmgr sync`. `fwupdmgr update` ignores tags and takes the newest release.

A YAML file defines what each ring serves. Keep it in version control:

```yaml
version: 1
rings: [dev, beta, preview, stable]   # promotion order
tag_prefix: firmirror                 # optional
components:
  - id: com.example.nic
    platform: 3a8f2c91e07b45d6        # digest of the GUIDs, tells platforms of one ID apart
    name: Example NIC                 # for readers
    versions: {dev: "2.90", beta: "2.80", preview: "2.80", stable: "2.80"}
  - id: com.example.old-nic
    hold: true                        # served by no ring, skipped by promotions
    versions: {dev: "2.10"}
```

- `bkc promote <ring> --bkc.file bkc.yml --metadata <path or URL>` creates the file or moves a ring on.
  `dev` takes the newest release of each component; other rings take what the previous ring serves, so
  promote in order. Comments in the file are not kept.
  - Moving a ring backwards (a rollback) needs `--allow-downgrade`.
  - `--dry-run` previews, `--component` limits to some IDs.
  - `--prune` removes entries for components no longer mirrored, and refuses to drop more than half the file
    without `--allow-mass-prune`.
- `bkc status [--ring R]` shows what each ring serves.
- `refresh --bkc.file <path or URL>` tags releases as the file says. Firmware the file does not name is
  served by no ring until promoted into `dev`. Without `--bkc.file`, no ring tags are published.
- `regen-metadata` republishes the stored metadata with the current rings and signing keys. Use it after the
  file or signing key changes.

Refreshes refuse, before mirroring, to publish a document that would:

- lack a ring tag the stored one has (`--force` overrides),
- drop a JCAT signature (`--stop-signing`),
- drop the base URL from locations (`--drop-base-url`).

The file decides what every host gets, so it is trusted input: use HTTPS (plain HTTP needs
`--bkc.allow-http`), keep credentials out of the URL, and keep it under 16 MiB.

Things to know:

- "Newest" means latest release date, not highest version. Same-day releases are ordered by timestamp, then
  checksum. Undated releases count as oldest. Check the `promote dev` table before committing.
- A component whose releases belong to different rings is published as several components with the same ID.
- fwupd resolves a device across all components with its GUID. When two components share one (common on
  Dell and HPE), the other can still move the device. Refresh logs each such pair.
- `hold: true` keeps a component out of every ring. With a `platform` it holds that component; without, it
  holds every component of that ID that has no entry. After removing a hold, promote its rings again.
- A version the file names that is no longer mirrored leaves its ring serving nothing. Refresh logs it.
- Concurrent runs can overwrite each other's metadata, and `concurrencyPolicy: Forbid` does not stop manual Jobs.

### Daemon

`firmirror daemon` runs refreshes and regenerations in one long-lived process, so promotions reach hosts
without starting a job. It takes the arguments of a refresh, and `--force`, `--stop-signing` and
`--drop-base-url` apply to every run.

- **Startup:** refreshes and publishes signed metadata even if unchanged. Exits with an error if it cannot
  publish; if it published but a vendor or cleanup failed, it keeps running.
- **Ring changes:** publishes again when `--bkc.file` changes (inotify for paths, polling every
  `--daemon.bkc-poll-interval` for URLs). Invalid or refused rings are logged and ignored; the last
  published ones stay in force.
- **Schedule:** refreshes every `--daemon.refresh-interval`, leaving unchanged documents alone.
- **Failures:** never end the daemon. They are retried after `--daemon.retry-interval`, doubling up to one
  refresh interval. A run exceeding `--daemon.refresh-timeout` publishes what it mirrored, counts as
  `partial`, and is retried.
- **Keys:** `jcat-tool` reads keys at each signing. An unchanged document is only re-signed at startup, so
  restart to apply a new key.
- **Signals:** the first stops new work and lets the current publish finish; the second ends the process.

Run one daemon per store, and no refresh job beside it.

`/metrics` and `/healthz` listen on `--daemon.metrics-address`. `/healthz` only shows the process is alive,
so alert on `firmirror_run_in_progress` staying at 1.

| Metric | |
|--------|-|
| `firmirror_refresh_runs_total{result}` | Refreshes: `success`, `partial` (errors, refused rings, timeout) or `failure` |
| `firmirror_refresh_duration_seconds` | Refresh duration (histogram) |
| `firmirror_refresh_last_success_timestamp_seconds` | Last successful refresh |
| `firmirror_refresh_new_components` | Components the last refresh mirrored |
| `firmirror_regen_runs_total{result}` | Regenerations: `success`, `unchanged` or `failure` |
| `firmirror_regen_last_success_timestamp_seconds` | Last successful regeneration |
| `firmirror_bkc_checks_total{result}` | Ring reads: `unchanged`, `changed` or `error` |
| `firmirror_bkc_last_check_timestamp_seconds` | Last successful ring read |
| `firmirror_bkc_last_change_timestamp_seconds` | Last ring change |
| `firmirror_run_in_progress{kind}` | 1 while a `refresh` or `regen` runs |

Go runtime and process metrics are also exported. The last-success timestamp is 0 until the first error-free
refresh after a start, so combine an age alert with `time() - process_start_time_seconds`.

### Incremental Updates

Firmirror records processed firmware in the metadata, so later runs only download new entries. To force
re-processing, delete the CAB file and its metadata entry.

Metadata is rewritten only when needed, since re-signing changes the JCAT and clients compare it to decide
whether to re-download. A run that mirrors nothing leaves it alone, unless the JCAT does not match the
metadata (an interrupted write) or lacks a signature while signing is configured.

A signed JCAT is never replaced by a checksum-only one without `--stop-signing`, and a run without signing
keys fails before mirroring. Changing the signing key does not re-sign an unchanged document.

Do not run two refreshes at once: a run that mirrors new firmware replaces what another published.

## Storage Backends

### Local Filesystem

The default backend. Write CAB packages and metadata directly to a directory on disk.

```bash
./firmirror refresh --output-dir=/data/firmware --hpe.enable --hpe.gens=gen11
```

### S3

Store firmware and metadata in an S3 bucket. Supports AWS S3 and S3-compatible services (MinIO, etc.) via the `--s3.endpoint` flag.

Requires `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` environment variables.

```bash
export AWS_ACCESS_KEY_ID=...
export AWS_SECRET_ACCESS_KEY=...

./firmirror refresh \
  --s3.enable \
  --s3.cleanup \
  --s3.bucket=my-bucket \
  --s3.prefix=firmirror \
  --s3.region=eu-west-1 \
  --hpe.enable --hpe.gens=gen11
```

S3 cleanup is opt-in. With `--s3.cleanup`, Firmirror replaces old metadata releases when their packages are rebuilt, then deletes every `.cab` object under the configured prefix that is not referenced by the updated metadata. Without the flag, rebuilt releases are appended and existing CAB objects are retained. Metadata and non-CAB objects are never deleted.

## Metadata Signing

Firmirror can sign LVFS metadata using the JCAT format, which is compatible with fwupd's signature verification.

1. **JCAT File Creation**: After compressing the metadata (`metadata.xml.zst`), a `.jcat` file is created
2. **Checksums**: The JCAT file always includes SHA256 checksums for integrity verification
3. **Digital Signature**: If certificate and private key are provided, the metadata is also signed with PKCS#7

### Generating a Self-Signed Certificate

```bash
contrib/makecert.sh
# Produces cert.pem and key.pem using GnuTLS certtool

./firmirror refresh --output-dir=/output/dir \
  --hpe.enable --hpe.gens=gen11 \
  --sign.certificate=cert.pem \
  --sign.private-key=key.pem
```

For production use, obtain certificates from a trusted Certificate Authority.

## Kubernetes Deployment

A Helm chart is available in `chart/` for deploying Firmirror as a CronJob, or as the [daemon](#daemon) with `--set daemon.enabled=true`.

```bash
helm install firmirror ./chart \
  --set vendors.hpe.enabled=true \
  --set vendors.hpe.gens=gen10\,gen11 \
  --set vendors.dell.enabled=true \
  --set vendors.dell.machinesId=0C60\,0C61
```

See [`chart/README.md`](chart/README.md) for the full configuration reference.

### S3 Storage with Kubernetes

```bash
helm install firmirror ./chart \
  --set vendors.hpe.enabled=true \
  --set vendors.hpe.gens="gen11" \
  --set storage.s3.enabled=true \
  --set storage.s3.bucket=my-bucket \
  --set storage.s3.region=us-east-1 \
  --set storage.s3.secretName=aws-credentials
```

## Vendor Details

### Dell

Fetches firmware from the Dell DSU catalog (`https://dl.dell.com/catalog/catalog.xml.gz`). Only firmware (ComponentType `FRMW`) and BIOS entries are included; drivers and applications are excluded.

Machine IDs are 4-character hexadecimal codes representing Dell machine types (e.g. `0C60` corresponds to the PowerEdge C6615 series). You can specify multiple IDs by repeating the flag. If no machine IDs are specified, **all** Dell firmware is included (this can take a very long time).

```bash
# Filter to specific machine types
./firmirror refresh --output-dir=/output --dell.enable --dell.machines-id=0C60 --dell.machines-id=0C61

# No filter: fetch all Dell firmware
./firmirror refresh --output-dir=/output --dell.enable
```

### HPE

Fetches firmware from HPE SDR repositories (`https://downloads.linux.hpe.com/SDR/repo/`). Supports Gen8 through Gen12 servers. Only `.fwpkg` packages are included (the LVFS-compatible format for HPE firmware).

### Lenovo

> **Beta.** Lenovo support has not been formally tested, on a device or
> otherwise. Expect rough edges, and check what it publishes before relying on it.

Fetches the firmware of ThinkSystem servers from Lenovo's catalog service
(`https://support.lenovo.com/services/ContentService/SearchDrivers`), which lists
the packages of a machine type, and from `download.lenovo.com`. Only what a BMC
flashes over Redfish is included: the XCC (BMC) and UEFI packages that name no
operating system (`_anyos_`). LXPM, drivers, utilities and images are left out.

Machine types are 4 characters (e.g. `7D2X` for the ThinkSystem SR645). At least
one is required: Lenovo lists its firmware per machine type, so there is no "all".
Each machine type is one query to the catalog, made at least 5 seconds apart, and
the packages of a machine type are all the releases the catalog still lists.

```bash
./firmirror refresh --output-dir=/output --lenovo.enable --lenovo.machine-types=7D2X --lenovo.machine-types=7D2Y
```

Things to know:

- Lenovo filters unknown clients, so requests to Lenovo use a browser-like user agent that names firmirror, as
  Lenovo agreed.
- The CAB holds the `.uxz` package as published, checked against the catalog's SHA1. Which of `.uxz` or `.upd`
  each XCC generation takes is not confirmed on a device.
- **Device GUIDs are not confirmed.** fwupd matches a device by the `SoftwareId` its BMC reports, which
  Lenovo's package metadata lacks. The layout used is `BMC-<software element ID>-10` (XCC) and
  `UEFI-<software element ID>-6` (UEFI), inferred from Lenovo's Redfish docs and fwupd's tests. Compare them
  with `fwupdtool get-devices` on a real XCC before relying on this mirror. Every run logs a warning.
- Builds with an odd milestone (the two digits after the first four characters of the build number) are
  unsigned and identified differently by fwupd: they are skipped.
- `--lenovo.catalog-url` and package locations cannot be read from a local mirror: Lenovo publishes none.

### Reading from a local mirror

Dell and HPE publish their repository over rsync as well as over HTTP, as
[HPE](https://downloads.linux.hpe.com/) documents, so a site that already keeps
a copy can mirror from that copy instead of from the vendor. `--hpe.base-url`
and `--dell.base-url` take whatever the copy is reachable as: an HTTP(S) URL, a
`file://` URL, or a plain directory, which is read where it sits with no web
server in front of it. A `file://` URL names the path as `file:///absolute/path`
or `file:relative/path`; one that names another host is refused.

```bash
# Mirror from directories kept up to date with rsync
./firmirror refresh --output-dir=/output \
  --hpe.enable --hpe.gens=gen11 --hpe.base-url=/srv/mirror/SDR/repo \
  --dell.enable --dell.machines-id=0C60 --dell.base-url=/srv/mirror/dell

# Or from an internal web server
./firmirror refresh --output-dir=/output \
  --hpe.enable --hpe.gens=gen11 --hpe.base-url=https://mirror.example.com/SDR/repo
```

The HPE base is the directory the `fwpp-<gen>` repositories sit in; the Dell one
is the directory `catalog/catalog.xml.gz` sits in.

Where the firmware is read from does not change what is published: the metadata
keeps pointing at the vendor's own location, which is the one a host reading the
repository can follow. Switching an existing mirror to a local copy therefore
rewrites nothing and costs no re-mirror. The firmware itself is still copied
into a temporary directory to be repackaged, so the mirror is only ever read.

## Development

### Running Tests

```bash
go test -v ./...
```

Note: Some tests require `fwupdtool` and `jcat-tool` to be installed.

### Project Structure

```
.
├── cmd/
│   ├── firmirror.go              # CLI entry point, flags, shared helpers
│   ├── refresh.go                # refresh
│   ├── bkc.go                    # bkc status, bkc promote
│   ├── daemon.go                 # daemon
│   └── regen.go                  # regen-metadata
├── pkg/
│   ├── firmirror/                # Core sync logic, storage backends
│   │   ├── firmirror.go          # FirmirrorSyncer: orchestration, publishing the metadata
│   │   ├── jcat.go               # Reading the stored JCAT
│   │   ├── baseurl.go            # Package locations, bare or under --firmware-base-url
│   │   ├── regen.go              # regen-metadata, reading published metadata
│   │   ├── vendor.go             # Vendor/Catalog/FirmwareEntry interfaces
│   │   ├── storage.go            # Storage interface
│   │   ├── storage_local.go      # Local filesystem storage
│   │   └── storage_s3.go         # S3 storage backend
│   ├── bkc/                      # Rollout rings: the definitions file, tagging, promotion
│   ├── daemon/                   # The daemon: scheduling, watching the rings, metrics
│   ├── lvfs/                     # LVFS AppStream XML types
│   ├── vendors/
│   │   ├── dell/                 # Dell vendor implementation
│   │   ├── hpe/                  # HPE vendor implementation
│   │   └── lenovo/               # Lenovo vendor implementation
│   └── utils/                    # Shared utilities (HTTP download, etc.)
├── chart/                        # Helm chart for Kubernetes deployment
├── contrib/                      # Helper scripts (certificate generation)
└── Dockerfile                    # Multi-stage Docker build
```

## License

[Apache License 2.0](LICENSE)
