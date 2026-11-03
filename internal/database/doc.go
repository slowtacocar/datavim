// Package database owns database sessions, query streams, schema metadata, and atomic row mutations.
// Callers serialize operations on a session and use separate sessions for separate tabs.
package database
