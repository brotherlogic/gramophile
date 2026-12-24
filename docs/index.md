# Welcome to Gramophile

Gramophile helps you organize your physical vinyl record collection, designed to work seamlessly with your Discogs account.

While Discogs is a great cataloging tool, it doesn't map your records to physical shelves, boxes, and compartments. Gramophile v1.0 adds a focused organization layer on top of Discogs so you can configure your storage spaces and quickly find where any record belongs.

## Core v1 Features

- **Seamless Discogs Collection Sync:** Automatically keeps your collection synchronized with Discogs in the background, handling rate limits and retries for you.
- **Physical Shelves & Boxes (Organisations):** Define custom physical storage layouts, shelf counts and widths, Discogs folder mappings, sorting rules, grouping, and overflow behavior.
- **Fast Record Lookup (`locate`):** Find any record's exact shelf, compartment, and position using interactive TUI search (including multi-copy selection) or direct lookup by release ID.
- **TUI & CLI Support:** Use the `gramophile` TUI for blessed v1 organization workflows, or the `gram` CLI for scriptable access to the same core commands (`login`, `user`, `state`, `config`, `org`, `locate`, `update`, `version`, `help`). Additional experimental commands are available exclusively in the `gram` CLI and labeled as experimental in `gram help`.
- **Reliable Background Syncing:** Long-running collection imports and refreshes run asynchronously in the background so the clients stay responsive.

## Getting Started

To learn how to use Gramophile:

- Read the [Onboarding Guide](onboarding.md) to connect your Discogs account via OAuth or manual token entry, check waitlist approval, and complete your initial sync.
- Read [Syncing Expectations](syncing.md) to understand how Gramophile updates and communicates with Discogs.
- Read the [Organisations Guide](organisations.md) to set up and manage your physical record shelves.
