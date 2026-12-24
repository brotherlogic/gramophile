# Onboarding Guide

To get started with Gramophile, you need to securely connect your Discogs account. This guide walks through the `gramophile` TUI onboarding flow, waitlist approval, and initial background collection sync.

## Connecting Your Discogs Account

Gramophile uses Discogs' official authorization process to access your collection. You never share your Discogs password.

1. **Launch `gramophile`:**
   Start the TUI by running `gramophile` (you can also authenticate from the CLI with `gram login`). When no saved token is found in `~/.gramophile`, the TUI opens the login screen.
2. **Choose Your Login Method:**
   - **Interactive Browser OAuth:** Open the generated official Discogs authorization URL in your browser, sign in if prompted, and click **Authorize**. Gramophile polls for completion and automatically saves your session token to `~/.gramophile`.
   - **Manual Token Entry (Headless / Remote Environments):** If you are running `gramophile` on a headless server or remote terminal without a browser, paste an existing Gramophile auth token directly into the TUI login input field and press Enter.

## Administrator Waitlist Approval

After you authenticate for the first time, new accounts are placed in a waitlist pending administrator approval:

- The `gramophile` TUI displays a **waitlist approval status screen** showing your authenticated Discogs username and current account state.
- Protected collection and organization commands remain unavailable while your account is awaiting approval.
- Once an administrator promotes your account to live, you can proceed straight past the waitlist screen.

## Initial Background Sync

When your account becomes active, Gramophile imports your Discogs collection automatically:

1. **Background Import:** Gramophile schedules an initial sync task in the background so you do not have to keep the terminal open.
2. **Page-by-Page Fetch:** Your records are retrieved from Discogs page-by-page. Depending on collection size and Discogs rate limits, this can take from a few seconds to several minutes.
3. **Ready to Organize:** Once the initial sync completes, `gramophile` opens directly to the main command prompt where you can run `configure org` to define your physical shelves, `org` to view your layout, and `locate` to find records.
