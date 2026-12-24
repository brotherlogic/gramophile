# Gramophile

Gramophile helps you organize your physical vinyl record collection (shelves, boxes, and compartments) backed by your Discogs account.

It ships two complementary clients that share your credentials (`~/.gramophile`) and local collection cache (`~/.gramophile_cache`):

- **`gramophile`** — Interactive Terminal User Interface (TUI) focused on blessed v1 organization workflows.
- **`gram`** — Command-Line Interface (CLI) with blessed v1 parity plus additional experimental commands.

## Installation

### Pre-built Binaries (GitHub Releases)

Download the binaries for your OS and architecture (`linux`, `darwin`, or `windows`; `amd64` or `arm64`) along with `checksums.txt` from the [GitHub Releases](https://github.com/brotherlogic/gramophile/releases) page:

- **TUI:** `gramophile_<os>_<arch>[.exe]`
- **CLI:** `gram_<os>_<arch>[.exe]`
- **Checksums:** `checksums.txt` (SHA-256)

#### Verify Checksums & Install

**Linux / macOS:**

```bash
# Verify SHA-256 checksums for the files you downloaded
sha256sum -c --ignore-missing checksums.txt   # Linux
# or: shasum -a 256 -c checksums.txt          # macOS (with matching files present)

# Make executable and move onto your PATH
chmod +x gramophile_<os>_<arch> gram_<os>_<arch>
mv gramophile_<os>_<arch> /usr/local/bin/gramophile
mv gram_<os>_<arch> /usr/local/bin/gram
```

**Windows (PowerShell):**

```powershell
Get-FileHash .\gramophile_windows_<arch>.exe -Algorithm SHA256
Get-FileHash .\gram_windows_<arch>.exe -Algorithm SHA256
# Compare hashes against checksums.txt, then place both binaries on your PATH.
```

### Install with Go

If you have Go installed (current Go version: `1.26.2`), you can install both binaries directly:

```bash
go install github.com/brotherlogic/gramophile/cmd/gramophile@latest
go install github.com/brotherlogic/gramophile/gram@latest
```

## Quickstart

Launch the interactive TUI:

```bash
gramophile
```

1. **Login (`login`):** If you are not yet authenticated, Gramophile guides you through connecting your Discogs account via interactive browser OAuth, or lets you paste an auth token directly (manual token entry) for headless or remote environments.
2. **Waitlist Approval & Initial Sync:** New accounts see an administrator waitlist approval status screen showing your Discogs username and account state until promoted to live. Once approved, Gramophile automatically syncs your Discogs collection in the background.
3. **Configure Physical Shelves (`configure org`):** At the main command prompt (press `h` to toggle help), run `configure org` (or `configure`) to define your physical spaces, shelf counts and widths, Discogs folder mappings, and sorting/grouping rules.
4. **View & Locate Records (`org` / `locate`):** Run `org` (or `org <name>`) to inspect your physical shelf layout. Run `locate` for interactive search (with multi-copy disambiguation) or `locate <release_id>` to jump straight to a record's shelf and slot position.

## `gram` CLI, Host Configuration & Updates

### CLI Parity & Experimental Commands

The `gram` CLI provides parity for blessed v1 workflows:

- **Blessed v1 commands:** `login`, `user`, `state`, `config`, `org`, `locate`, `update`, `version`, `help`

Additional CLI commands (such as wantlist, sales, listening, and cleaning helpers) are also available and explicitly grouped under `Experimental commands:` when you run:

```bash
gram help
```

### Server Host Configuration (`GRAMOPHILE_HOST`)

Both `gramophile` and `gram` connect over verified TLS to `gramophile-grpc.brotherlogic-backend.com:443` by default. To target a different endpoint, set `GRAMOPHILE_HOST` to `host` or `host:port` (without a URL scheme; omitting the port defaults to `443`):

```bash
export GRAMOPHILE_HOST=your-host.example.com:443
```

### Updates

- **`gramophile` (TUI):** Automatically checks for official GitHub Releases, verifies SHA-256 checksums, applies the update, and restarts. Auto-update checks are suppressed on development builds.
- **`gram` (CLI):** Checks for newer releases at most once every 24 hours on interactive terminal sessions and prints a single-line notice to `stderr` so piped `stdout` stays clean. Run `gram update` to download, verify, and replace the binary (pass `--force` to overwrite a development build).

## Documentation

- [Welcome & Overview](docs/index.md) — Core v1 features and concepts.
- [Onboarding Guide](docs/onboarding.md) — TUI Discogs OAuth login, manual token entry, waitlist approval, and initial sync.
- [Organisations Guide](docs/organisations.md) — Configuring physical spaces, virtual folders, capacities, grouping, and overflow rules.
- [Syncing Expectations](docs/syncing.md) — How background syncing, rate limits, schedules, and retries work.
- [v1 Requirements](v1/requirements.md) — Feature definitions and user journeys for the v1 release.
