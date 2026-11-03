package main

import (
	"context"
	"database/sql/driver"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	sf "github.com/snowflakedb/gosnowflake/v2"
)

type pageRequest struct {
	size  int
	reply chan pageReply
}
type pageReply struct {
	result *Result
	more   bool
	err    error
}

// A single worker owns the driver and only advances it when a page is requested.
// The driver and database may still buffer data ahead of our reads.
type resultStream struct {
	ctx      context.Context
	cancel   context.CancelFunc
	requests chan pageRequest
	done     chan struct{}
}

func (d *Database) stream(ctx context.Context, query string) *resultStream {
	ctx, cancel := context.WithCancel(ctx)
	s := &resultStream{ctx: ctx, cancel: cancel, requests: make(chan pageRequest), done: make(chan struct{})}
	go func() {
		defer close(s.done)
		started := time.Now()
		var err error
		if d.pg != nil {
			err = d.streamPostgres(ctx, query, s, started)
		} else {
			err = d.streamSQL(ctx, query, s, started)
		}
		if err != nil && ctx.Err() == nil {
			select {
			case req := <-s.requests:
				req.reply <- pageReply{err: err}
			case <-ctx.Done():
			}
		}
	}()
	return s
}

func (s *resultStream) fetch(size int) pageReply {
	req := pageRequest{size: size, reply: make(chan pageReply, 1)}
	select {
	case s.requests <- req:
	case <-s.ctx.Done():
		return pageReply{err: s.ctx.Err()}
	case <-s.done:
		return pageReply{err: errors.New("result stream is closed")}
	}
	select {
	case reply := <-req.reply:
		return reply
	case <-s.ctx.Done():
		return pageReply{err: s.ctx.Err()}
	}
}
func (s *resultStream) close() { s.cancel(); <-s.done }

func (s *resultStream) serve(columns []string, next func() ([]Cell, error), affected func() int64, started time.Time) error {
	var pending []Cell
	elapsed := time.Since(started)
	for {
		var req pageRequest
		select {
		case req = <-s.requests:
		case <-s.ctx.Done():
			return s.ctx.Err()
		}
		fetchStarted := time.Now()
		r := &Result{Columns: append([]string(nil), columns...), Affected: -1}
		if pending != nil {
			r.Rows = append(r.Rows, pending)
			pending = nil
		}
		var err error
		// One-row lookahead makes exact page boundaries and empty results unambiguous.
		for len(r.Rows) <= req.size {
			var row []Cell
			row, err = next()
			if err != nil {
				break
			}
			if len(r.Rows) == req.size {
				pending = row
				break
			}
			r.Rows = append(r.Rows, row)
		}
		if err != nil && !errors.Is(err, io.EOF) {
			req.reply <- pageReply{err: err}
			return nil
		}
		more := pending != nil
		if !more {
			r.Affected = affected()
		}
		elapsed += time.Since(fetchStarted)
		r.Elapsed = elapsed
		r.prepare()
		req.reply <- pageReply{result: r, more: more}
		if !more {
			return nil
		}
	}
}

func (d *Database) streamPostgres(ctx context.Context, query string, s *resultStream, started time.Time) error {
	if d.pg.IsClosed() {
		fresh, err := connectDatabase(ctx, d.profile, d.limit)
		if err != nil {
			return err
		}
		d.pg = fresh.pg
	}
	multi := d.pg.PgConn().Exec(ctx, query)
	defer multi.Close()
	// Simple protocol preserves buffer-wide transaction semantics. Skip preceding
	// statement results and leave the final reader open for incremental consumption.
	remaining := postgresStatementCount(query, d.pg.PgConn().ParameterStatus("standard_conforming_strings") != "off")
	for multi.NextResult() {
		rr := multi.ResultReader()
		remaining--
		if remaining > 0 {
			if _, err := rr.Close(); err != nil {
				return err
			}
			continue
		}
		columns := make([]string, len(rr.FieldDescriptions()))
		for i, f := range rr.FieldDescriptions() {
			columns[i] = f.Name
		}
		affected := int64(-1)
		next := func() ([]Cell, error) {
			if rr.NextRow() {
				raw := rr.Values()
				row := make([]Cell, len(raw))
				for i, v := range raw {
					row[i] = formatCell(v)
				}
				return row, nil
			}
			tag, err := rr.Close()
			if err != nil {
				return nil, err
			}
			affected = tag.RowsAffected()
			if err = multi.Close(); err != nil {
				return nil, err
			}
			return nil, io.EOF
		}
		return s.serve(columns, next, func() int64 { return affected }, started)
	}
	if err := multi.Close(); err != nil {
		return err
	}
	return s.serve(nil, func() ([]Cell, error) { return nil, io.EOF }, func() int64 { return 0 }, started)
}

func (d *Database) streamSQL(ctx context.Context, query string, s *resultStream, started time.Time) error {
	if d.driver == "snowflake" {
		ctx = sf.WithMultiStatement(ctx, 0)
	}
	conn, err := d.sql.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	// Raw driver rows expose HasNextResultSet without database/sql closing the
	// final set. Driver objects remain inside this callback for their lifetime.
	return conn.Raw(func(raw any) error {
		q, ok := raw.(driver.QueryerContext)
		if !ok {
			return errors.New("driver does not support streaming queries")
		}
		rows, err := q.QueryContext(ctx, query, nil)
		if err != nil {
			return err
		}
		defer rows.Close()
		if sets, ok := rows.(driver.RowsNextResultSet); ok {
			for sets.HasNextResultSet() {
				if err := sets.NextResultSet(); err != nil {
					return err
				}
			}
		}
		columns := rows.Columns()
		values := make([]driver.Value, len(columns))
		return s.serve(columns, func() ([]Cell, error) {
			if err := rows.Next(values); err != nil {
				return nil, err
			}
			row := make([]Cell, len(values))
			for i, v := range values {
				row[i] = formatCell(v)
			}
			return row, nil
		}, func() int64 { return -1 }, started)
	})
}

// Cached pages live in private temporary files, keeping memory proportional to
// one page rather than the total rows visited. They are removed with the query.
type QueryPager struct {
	mu                         sync.Mutex
	stream                     *resultStream
	dir                        string
	size, index, pages, loaded int
	more                       bool
	failure                    error
	closed                     bool
	stopCleanup                func() bool
	endContext                 context.CancelFunc
}
type PageView struct {
	Result               *Result
	Index, Loaded        int
	Previous, Next, More bool
	Complete             bool
}

func (d *Database) StartQuery(ctx context.Context, query string, size int) (*QueryPager, PageView, error) {
	dir, err := os.MkdirTemp("", "datavim-results-*")
	if err != nil {
		return nil, PageView{}, err
	}
	p := &QueryPager{stream: d.stream(ctx, query), dir: dir, size: max(1, size), index: -1, more: true}
	v, err := p.Move(1)
	if err != nil {
		p.Close()
		return nil, PageView{}, err
	}
	return p, v, nil
}
func (p *QueryPager) pagePath(index int) string {
	return filepath.Join(p.dir, fmt.Sprintf("%d.gob", index))
}
func (p *QueryPager) Move(delta int) (PageView, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return PageView{}, errors.New("result cache is closed")
	}
	index := p.index + delta
	if index < 0 || index > p.pages || index == p.pages && !p.more {
		return PageView{}, errors.New("no further page")
	}
	var r *Result
	if index == p.pages {
		if p.failure != nil {
			return PageView{}, p.failure
		}
		reply := p.stream.fetch(p.size)
		if reply.err != nil {
			p.failure = reply.err
			p.more = false
			return PageView{}, reply.err
		}
		r = reply.result
		r.RowOffset = p.loaded
		f, err := os.OpenFile(p.pagePath(index), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			p.failure = err
			p.more = false
			p.stream.cancel()
			return PageView{}, err
		}
		err = gob.NewEncoder(f).Encode(r)
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			p.failure = err
			p.more = false
			p.stream.cancel()
			return PageView{}, err
		}
		p.pages++
		p.loaded += len(r.Rows)
		p.more = reply.more
	} else {
		f, err := os.Open(p.pagePath(index))
		if err != nil {
			return PageView{}, err
		}
		err = gob.NewDecoder(f).Decode(&r)
		f.Close()
		if err != nil {
			return PageView{}, err
		}
	}
	p.index = index
	return PageView{Result: r, Index: index, Loaded: p.loaded, Previous: index > 0, Next: index+1 < p.pages || p.more, More: p.more, Complete: !p.more && p.failure == nil}, nil
}
func (p *QueryPager) Close() {
	if p == nil {
		return
	}
	p.stream.close()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	p.closed = true
	if p.endContext != nil {
		p.endContext()
	}
	if p.stopCleanup != nil {
		p.stopCleanup()
	}
	os.RemoveAll(p.dir)
}

func (p *QueryPager) cleanupWith(ctx context.Context, cancel context.CancelFunc) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		cancel()
		return
	}
	p.endContext = cancel
	p.stopCleanup = context.AfterFunc(ctx, p.Close)
}

// Stop releases the live stream while leaving already fetched pages readable.
func (p *QueryPager) Stop() {
	p.stream.close()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.more {
		p.failure = context.Canceled
		p.more = false
	}
	if p.endContext != nil {
		p.endContext()
	}
}
