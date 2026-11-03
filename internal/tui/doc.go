// Package tui coordinates the interactive workbench. All widget state belongs
// to its event loop; background work returns through Workbench.post. Each tab
// owns its editor, connection, pager, and buffered edits. Database transactions
// and Neovim RPC implementation details remain in their own packages.
package tui
