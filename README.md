# datavim

A Go terminal SQL workbench with a real `nvim --embed` editor above a fast,
mouse-scrollable results table. PostgreSQL and Snowflake connections are
selected and configured inside the app.

## Install

Build from source on Linux or macOS. Install Git, Make, **Go 1.27.3 or newer**,
and **Neovim 0.9 or newer**.
`go` and `nvim` must be on your PATH. AWS IAM/SSO connections also need
AWS CLI v2 available as `aws` for interactive sign-in.

```sh
git clone git@github.com:tryfragile/datavim.git
cd datavim
make install
```

`make install` builds `bin/dvim` and symlinks it into `~/.local/bin/dvim`.
Keep the checkout in place; rerun `make install` if you move it. Add the install
directory to your shell's PATH if needed (also put this line in `~/.zshrc` or
`~/.bashrc`):

```sh
export PATH="$HOME/.local/bin:$PATH"
dvim
```

For a build without installing, run `make build`, then `./bin/dvim`.
On launch, an installed checkout checks its tracked Git branch in the background.
If new commits exist, datavim offers **Later** or **Update**. Accepting runs
`git pull --ff-only` and rebuilds the installed binary; restart `dvim` afterward.
The current session stays open. Local changes or a diverged branch stop the
update with an explanation. Offline checks fail silently, and no prompt appears
when the checkout is current. Git must be installed and able to access the
repository without an interactive login prompt (for example, an SSH key).
You can also update manually with `git pull --ff-only` and `make install` from
the checkout.
No Python runtime, database CLI, or Neovim plugin installation is required.

## Configure and connect

Launch `dvim` with no arguments. On first launch, use the connection picker to
create a profile; later, **F2** opens Connections and Settings. Connections are
selected per tab, and **Ctrl+T** asks which connection to use for a new query tab.
Run `SELECT 1;` with **F5** to verify the connection.

For PostgreSQL, create a connection with Engine **PostgreSQL**, choose
**libpq / .pgpass** or **AWS IAM / SSO**, and enter the host, port, database, and
user. IAM also needs an AWS profile and region. For Snowflake, first create a
Snowflake `connections.toml` profile as shown below, then select it in the app.
**Enabled schemas** accepts comma-separated names; leave it blank to discover
all visible user schemas. **Read-only session** is optional and off by default.

Settings are saved to `~/.config/datavim/config.toml` on Linux, respecting
`XDG_CONFIG_HOME`; on macOS the default is
`~/Library/Application Support/datavim/config.toml` (Go's user config directory).
Use **Settings** to change page size or opt into your full Neovim configuration.
The bundled lightweight editor configuration is the default.

You can also edit the TOML file while the app is closed. This example covers
all three connection types; replace the example names and hosts with yours.
See also [config.example.toml](config.example.toml):

```toml
page_size = 200
nvim_config = false

[connections."Local PostgreSQL"]
driver = "postgresql"
auth = "password"
host = "localhost"
port = 5432
dbname = "my_database"
user = "my_user"
sslmode = "disable" # Local development; use require/verify-full for remote TLS.
enabled_schemas = ["public"]

[connections."RDS PostgreSQL"]
driver = "postgresql"
auth = "iam"
host = "my-database.example.us-east-1.rds.amazonaws.com"
port = 5432
dbname = "my_database"
user = "my_iam_database_user"
aws_profile = "my-sso-profile"
region = "us-east-1"

[connections."Snowflake"]
driver = "snowflake"
connection_name = "analytics"
enabled_schemas = ["PUBLIC"]
```

For password-authenticated PostgreSQL, use `~/.pgpass` (or `PGPASSFILE`) with
one line per connection, then restrict its permissions:

```text
localhost:5432:my_database:my_user:your_password
```

```sh
chmod 600 ~/.pgpass
```

Standard libpq environment settings such as `PGPASSWORD` also work. Saved
profile strings support environment references, for example
`password = "${MY_DATABASE_PASSWORD}"`. IAM connections generate their tokens
at runtime; the RDS user must already have IAM database authentication enabled.
Configure your AWS SSO profile using `aws configure sso`, then enter its name
in the app. Expired SSO credentials prompt with a device URL and code in the TUI.

For Snowflake, create `~/.snowflake/connections.toml` (or put it under
`SNOWFLAKE_HOME`) with a named profile:

```toml
[analytics]
account = "my-org-my-account"
user = "my_user"
authenticator = "externalbrowser"
warehouse = "MY_WAREHOUSE"
database = "MY_DATABASE"
schema = "PUBLIC"
role = "MY_ROLE"
```

```sh
chmod 600 ~/.snowflake/connections.toml
```

Restart `dvim` after creating the Snowflake file; its named profiles are
discovered automatically. The connection form can also reference a profile in
a custom connections-file path. For password or key-pair authentication, use
the corresponding Snowflake profile fields instead of `externalbrowser`.

Run a query with **F5** (or **Ctrl+Enter** in terminals with extended keyboard
reporting). Open a table with **Ctrl+Space**. Cell edits remain staged until
**Apply / F6**; connection permissions still determine what the database allows.


The workspace opens with your saved tabs. Use **F2** or the Tab connection button
to choose the active tab's database, create or edit connection profiles, or
change application settings. An unassigned tab opens the connection picker.
Changing a connection keeps that tab's SQL buffer and clears its results;
failed connection attempts leave its previous session available.

| Key | Action |
| --- | --- |
| Ctrl+Enter / F5 | Execute the entire editor buffer |
| F1 | Show all shortcuts (the footer also follows the focused pane) |
| F2 | Connections and settings |
| Ctrl+Space | Fuzzy search tables across all saved connections |
| Ctrl+F (results focused) | Fuzzy search result columns and jump to one |
| Ctrl+J | Move down through editor splits, then focus results |
| Ctrl+K | Return from results to editor; navigate up within editor splits |
| F3 | Copy the device-login URL while waiting for AWS sign-in |
| F4 | Cancel the active tab's query, stream, connection, or sign-in |
| Ctrl+T / + New | New workspace tab |
| Ctrl+[ / Ctrl+] | Previous / next tab in sidebar order |
| Ctrl+PageUp / Ctrl+PageDown | Previous / next tab aliases |
| F8 / tab × | Close the tab and cancel its running operation |
| Ctrl+Q | Save the workspace and quit |
| Mouse wheel | Scroll the pane under the pointer |
| Shift+wheel / horizontal wheel | Scroll results horizontally |
| Arrow keys / PageUp / PageDown | Navigate results when focused |
| y / Ctrl+C | Copy the selected result cell through OSC 52 |
| Paste (table results) | Replace and stage the selected cell value directly |
| Shift+Enter | Follow foreign keys from the selected cell in a table tab |
| Enter (table results) | Edit the selected cell |
| Delete (table results) | Mark a row for deletion; repeat to undo |
| Insert / a (table results) | Add a blank row directly to the table |
| F6 / Apply | Commit this tab’s pending edits in one transaction |
| F7 / Discard | Discard this tab’s pending edits |
| [ / ] or Previous / Next buttons | Previous / next result page when results are focused |

The results table has fixed headers and row numbers, clickable cells, and
vertical/horizontal scrollbar tracks that support clicking and dragging. Only
visible rows and columns are drawn; scrolling does not construct offscreen
cells. Every wheel step is applied in order, while wheel/hover redraws are
coalesced on the frame timer to avoid a screen repaint for each input escape.
Clicks and keyboard input redraw immediately. Values are formatted once when loading results. Column widths cap at
64 characters; NULLs are visually distinct from empty strings.

Click a cell or select it with the arrow keys, then press **y** or **Ctrl+C** to
copy its full value to your terminal clipboard via OSC 52. Copying includes text
beyond the visible column width and preserves original newlines and tabs. NULL
copies as `NULL`; an empty string copies as empty text. Paste using your usual
clipboard shortcut in the destination application.

## Tabs and persistence

**Ctrl+[** selects the previous tab and **Ctrl+]** selects the next tab in
sidebar order, wrapping at either end.

Ctrl+[ uses extended keyboard reporting so it can be distinguished from Escape.
Bare Escape remains available to Neovim and dismisses popups. Legacy Ctrl+] is
also supported. Switching tabs dismisses the table/relationship picker.

Each workspace tab has an independent Neovim editor (including undo history
while running), database session, results table, error pane, and scroll/selection
state. Multiple tabs can run queries concurrently. Results are delivered to
the tab that submitted the query even if you switch away. A marker indicates
work running in a background tab or a result you have not viewed yet.

Opening a new tab first asks you to choose its connection. Cancelling leaves
the existing tabs unchanged. Each new tab starts with an empty SQL buffer and
its own session for the connection you selected. The left sidebar shows a live two-line SQL preview for each tab, with its
connection underneath. Click an entry to switch, × to close, or + New query to
open another tab. Scroll the sidebar to browse tabs; keyboard switching brings
the active tab into view. Closing
the last tab creates a fresh blank tab. Neovim's `:q` closes its workspace tab;
Ctrl+Q exits the application.

Tabs, order, active tab, current SQL buffers, filenames, cursor positions, and
connection selections autosave to `~/.config/datavim/workspace.json` with mode
0600 (respects `XDG_CONFIG_HOME`). The final save captures all buffers before
shutdown. Saving the workspace does not write changes back to the SQL files;
use `:write` for that. Closing a tab removes it from the saved workspace.

Restored editors and database sessions initialize lazily. Queries are never
executed automatically, and results are session-only: restored tabs start with
empty result tables. Database credentials remain in the existing connection
stores; the workspace records only connection names.

## Query and table tabs

**Query tabs** (Ctrl+T) keep the full SQL editor and accept arbitrary SQL, as before.
**Table tabs** (Ctrl+Space → select a table) have a shorter Neovim editor above
larger results. The editor contains SQL appended after `SELECT * FROM` and the
quoted table name:

```sql
WHERE status = 'active'
ORDER BY created_at DESC
LIMIT 100
```

The buffer is appended verbatim, so `LIMIT`, `OFFSET`, and other SQL clauses
work as supported by the database. An empty buffer selects all rows using
normal result pagination. The table name, tab type, and buffer persist with the
workspace. Restoring a workspace does not run SQL.
Selecting an unloaded restored table in the picker runs its saved filter. Loading
results keeps the current focus, so it will not interrupt typing in the editor.

**Shift+Enter** with a result cell selected opens related rows in table tabs.
The popup lists declared incoming and outgoing foreign keys involving that
column: an order's `id` can show referencing order items, while an item's
`order_id` can show the referenced order. Enter or clicking a relationship opens
its table with a generated `WHERE` clause and runs it. The popup fits its
contents, with one destination per line; column names appear only when needed to
distinguish multiple paths to the same table. Existing table tabs are
reused and their filter is replaced. If the target tab is busy, its old operation
is cancelled before the new filter runs. Composite keys use every key column
from the selected row, and NULL keys do not produce a link. Identifiers and cell
values are escaped separately. Query tabs do not offer FK navigation because
their source table and columns can be ambiguous.

Foreign keys refresh with the hourly disk metadata cache, respecting each
connection's enabled schemas. PostgreSQL uses declared catalog constraints;
Snowflake uses declared imported keys when available. Relationships are not
inferred from column names. Ctrl+R refreshes metadata in the relationship popup;
Esc closes it. Shift+Enter, like Ctrl+Enter, requires extended keyboard reporting.

## Editing table rows

Table tabs with a declared primary key support **Enter** to edit a cell,
**Delete** to mark a row for deletion after confirmation, and **Insert** or **a**
to add a blank row directly to the table. The new row is selected so you can
fill its cells using Enter or paste. Query tabs, tables without a primary key,
generated columns, and connections configured read-only do not offer editing.

Cell editors support multiline text and an explicit NULL checkbox for nullable
columns. **Ctrl+Enter** stages the value; Tab moves to the buttons. Pasting with a
cell selected replaces its value directly and stages the change without a dialog.
New-row cells you leave untouched are omitted from the INSERT, allowing database
defaults and generated values to apply. Required values must be filled before
Apply can succeed.

Updates and deletes use every column of the original primary key, even when
changing a key value. Primary-key and column metadata are rechecked before the
write; PostgreSQL locks the table against schema changes for that transaction.
Values use bound parameters. Edits stay local until **Apply / F6** commits all
pending updates, inserts, and deletes for the tab in **one transaction**. Every
statement must affect exactly one row; any failure rolls the entire batch back
and retains the pending edits for correction. **Discard / F7** restores the
original results. Updated rows show *, inserts +, and deletions - with struck
text. Repeat Delete to unmark a deletion; deleting a staged insert cancels it.
Pending changes survive paging and switching tabs. Rerunning, replacing a table
filter, reconnecting, closing, or quitting requires resolving pending edits.
Pending table edits are held in memory, not saved across restarts. Results
refresh after a successful Apply. Writes are never retried automatically.

**Ctrl+F** with results focused opens a fuzzy column picker. Enter selects the
column and brings it into view without changing the current row, vertical
scroll position, or page. It searches the actual result headers, so aliases and
computed columns in query tabs work too. Duplicate column names include their
position. Esc returns to the results; Ctrl+F in Neovim retains its editor binding.

## Table search

**Ctrl+Space** opens a fuzzy table picker across all saved connections. Each result shows its connection name,
which is also searchable.
Type any subsequence of a table name, or include its schema/database in the
search. Use arrows or Ctrl+N/P to select a match and **Enter** to open a new tab
and immediately run `SELECT * FROM …;` in a **table tab**. Each connection/table
has at most one table tab: selecting an already open table focuses it and keeps
its filter. The tab uses the selected table’s connection and has its own result stream. Identifiers are quoted separately, preserving mixed case and
names containing spaces or punctuation. Esc closes the picker; Ctrl+R forces a metadata refresh for all connections. The picker searches all names and shows the first 200 matches.

Each connection has an **Enabled schemas (blank = all)** list in its editing
form. Comma-separated schema names restrict introspection and picker results;
a blank list includes all visible user schemas. Snowflake schema matching is
case-insensitive. For example, set `enabled_schemas = ["PUBLIC", "ANALYTICS"]`
to discover only those schemas. This filter controls discovery; it does not prevent
manually querying other schemas.

Tables and views are introspected within each connection's configured database.
Snowflake queries include database, schema, and table; PostgreSQL queries use
schema and table. Metadata refreshes use a separate connection so they can run
while a tab is executing or holding a paginated result. The picker stays usable
with cached names during refreshes or database outages. If AWS needs sign-in, the
picker shows its device URL and code; F3 copies the URL and F4 cancels refresh.

Names are cached under `~/.cache/datavim/catalog/` (respects `XDG_CACHE_HOME`),
with private directory/file permissions. Cache identities include the resolved
connection settings, including referenced Snowflake database and role, so
unrelated connections do not share metadata. Cache files contain table names,
object types, foreign-key mappings, and fetch timestamps. Cached names load on opening the picker;
saved connections are checked in the background and stale metadata refreshes
after an hour. Failed refreshes retain the previous cache, and Ctrl+R retries.

## Connections

datavim reuses `~/.config/datavim/config.toml` (respects `XDG_CONFIG_HOME`).
Connection forms save this file with mode 0600. There are no configuration
arguments to pass when launching the app.

Existing settings from `~/.config/datatui/config.toml` are copied automatically
on first launch if the new config does not exist. The original file is retained.

**Snowflake:** profiles in the existing `connections.toml` appear automatically,
using `SNOWFLAKE_HOME`, `~/.snowflake`, or the XDG config directory. datavim saves
profile references rather than copying credentials. Password, external-browser
SSO, OAuth token, programmatic access token, and RSA key-pair authentication are
supported by the official Snowflake Go driver. Connection forms select the
saved profile and optionally its connections file.

**PostgreSQL IAM:** the form accepts host, port, database, user, AWS profile, and
region. AWS SDK credentials generate a fresh RDS IAM token when connecting;
SSL is required and tokens are never written to the config. Expired SSO
credentials trigger `aws sso login --use-device-code --no-browser`. The tab shows
the device-code URL, user code, and live sign-in status while awaiting browser
approval. F3 or Copy URL copies the link to your terminal clipboard; Copy code
copies the code. After approval, the connection (and any explicitly submitted
query waiting on it) continues automatically. F4 cancels cleanly. AWS login
failures show their actual error output. Login URLs and codes are not persisted.
The connection form includes an optional read-only session checkbox, disabled by default.

**PostgreSQL local / password:** select libpq / .pgpass authentication. Standard
PostgreSQL environment settings, `.pgpass`, service files, and saved DSNs are
handled by pgx. Profile strings can reference `${ENVIRONMENT_VARIABLE}`.

Sessions persist between queries within each tab. Both engines use autocommit; explicit SQL
`BEGIN` / `COMMIT` / `ROLLBACK` remain available. Multiple statements are
submitted together and the final result set is displayed. Results are fetched in
pages of 200 rows by default; change **Rows per page** in Settings for the next
query. Next advances the existing stream, without adding LIMIT/OFFSET or rerunning
the SQL. Previous and already visited pages come from private temporary files;
only the current page is retained by the table. Row numbers continue across pages.
The page bar shows rows fetched until the stream ends, then the total row count.

The application only reads another page when requested (plus one lookahead row).
PostgreSQL can compute and buffer rows ahead of those reads; a live stream does
not guarantee that all computation is deferred until paging. Snowflake normally
finishes execution first and downloads results in chunks; its driver may prefetch
one chunk ahead. Server, driver, and network buffers are separate from the page
cache. Rerunning a query, switching its connection, closing its tab, or quitting
releases the stream and removes its cache. F4 stops a live stream or page fetch and keeps cached
pages available; run the query again to restart the stream. Results and page
caches are not restored after restarting the app.
One operation runs at a time per tab, outside the UI thread. PostgreSQL reconnects on
the next execution if cancellation closed its transport.

## Embedded editor

The terminal cursor follows Neovim’s `guicursor` settings: a block in normal
mode, a bar in insert mode, and an underline in replace mode.

New buffers start empty. The app bundles a lightweight snapshot of the personal
Neovim config: Space leader, relative line numbers, mouse selection, 2-space
indentation, case-sensitive search, Modus Vivendi, autopairs, surround editing,
a statusline, which-key hints, and buffer-only completion. No plugin manager,
downloads, language servers, project indexing, file tree, Git integration, or
session manager are loaded.

- Space+a selects all; Space+s saves; Space+q writes and quits.
- Space+y copies a motion or visual selection through the terminal clipboard;
  Space+yy copies a line, including through SSH/tmux.
- Standard yanks also copy through OSC 52. When the terminal does not answer
  clipboard reads, `p` uses the last editor yank. The terminal's paste shortcut
  can insert text copied from another app.
- Visual J/K move selected lines; </> retain selections while indenting.
- Ctrl+H/J/K/L navigate Neovim splits. Insert-mode Ctrl+J/K/P retain their editor
  behavior. Tab accepts completion; Enter inserts a newline.
- Shift+H/L and [b/]b cycle buffers; Space+w/W close them.
- Drag selects text, right-click extends a selection, and the wheel scrolls one
  editor line at a time.

Use `:edit path.sql` and `:write path.sql` to open and save files. Settings can
opt into the full personal Neovim configuration on the next launch. Plugin
runtime files and licenses are bundled under `internal/editorassets/nvim` and
extracted to a versioned cache directory on first use; Python is not required.

Ctrl+Enter needs extended keyboard reporting. The app's terminal library
negotiates Kitty and xterm protocols and supports both encodings. For tmux, use
`extended-keys on` and preferably `extended-keys-format csi-u`. F5 works when a
terminal cannot distinguish modified Enter from ordinary Enter.

## Build and validation

Requires Go 1.27.3+ and Neovim 0.9+. Automated tests additionally need a C compiler
for their SQLite fixtures; SQLite is not included in the installed application.

```sh
make build
make install
make test
make bench
DATAVIM_LIVE_TESTS=1 go test -run 'TestLive(Databases|Pagination)' -v ./internal/database
```

The live tests use saved connections and run constant SELECTs, a read-only
session check, and a bounded query-cancellation check. Tests cover real Neovim
editing, configuration, mouse scrolling, Unicode and NULL rendering, query error
recovery, connection forms and switching, per-tab isolation, background results,
autosave/restart recovery, tab controls, cancellation, and cleanup.

A 160×45 simulated-screen benchmark with 10,000 rows measured about 4.5–5 ms per
viewport draw at 20, 200, and 2,000 columns on this machine. This measures local
rendering, not network query time or terminal transmission. The binary uses
viewport dimensions rather than total column count to bound rendering work.

## Code layout

```text
cmd/dvim/              executable entry point
internal/config/       saved settings, profiles, and config paths
internal/database/     PostgreSQL/Snowflake sessions, streaming, metadata, and writes
internal/editor/       Neovim process, RPC grid, rendering, and input
internal/editorassets/ bundled Neovim configuration and plugin assets
internal/workspace/    saved tab models and atomic workspace persistence
internal/updater/      Git update checks and installation
internal/theme/        terminal palette and clipped drawing primitives
internal/tui/          application lifecycle, tabs, dialogs, pickers, and result table
internal/testutil/     SQLite fixtures and simulated screens used only by tests
```

The entry point loads settings and starts the TUI. Database sessions and editor
RPC details stay private to their packages; the TUI coordinates them through
methods and editor callbacks. Each tab owns its session, pager, and pending
edits. Background workers post UI changes through the workbench event queue.
The database package handles transaction boundaries; the TUI stages edits and
submits a complete batch only when Apply is selected.

Tests live beside the code they exercise. SQLite fixtures are injected by tests
and are not linked into `dvim`. Build and self-update commands both target
`./cmd/dvim`.
