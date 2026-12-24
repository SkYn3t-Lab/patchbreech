// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package postgres

// A small pool of connections to one PostgreSQL server, for a program that
// runs for months and asks many small questions: never more than a set
// number open, each one checked before it is handed out again after a rest,
// and new ones made when the server has been restarted.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Pool is safe for use by many goroutines at once.
//
// A connection goes back to the pool as the session it was: outside any
// transaction, and otherwise unchanged. So nothing that changes a session
// goes through query or exec: no SET, no session-level advisory lock, no
// temporary table. Inside tx, SET LOCAL and pg_advisory_xact_lock end with
// the transaction and are safe.
type Pool struct {
	cfg *Config
	max int
	// slots holds one token for each connection in use: taking a
	// connection waits here when all are out.
	slots chan struct{}
	// checkAfter is how long a connection may rest before it is checked
	// with a round trip to the server when it is next wanted. At zero,
	// which is how a pool starts, every connection is checked every time:
	// one more round trip for each request, and a server that was
	// restarted is never noticed by a request failing. Raising it trades
	// that round trip for requests that fail once after a restart.
	checkAfter time.Duration

	mu     sync.Mutex
	idle   []*Conn // the most recently used last
	closed bool
}

// NewPool makes a pool that opens connections as they are needed, at most
// max at a time.
func NewPool(cfg *Config, max int) *Pool {
	if max < 1 {
		max = 1
	}
	return &Pool{cfg: cfg, max: max, slots: make(chan struct{}, max)}
}

// pgOpenPool reads a postgres:// address and proves it by opening the first
// connection, so a wrong address, password or certificate is reported when
// the program starts and not at its first query.
func pgOpenPool(ctx context.Context, address string, max int) (*Pool, error) {
	cfg, err := ParseAddress(address)
	if err != nil {
		return nil, err
	}
	p := NewPool(cfg, max)
	c, err := p.acquire(ctx)
	if err != nil {
		return nil, err
	}
	p.release(c)
	return p, nil
}

// acquire takes a connection out of the pool, for release to give back.
func (p *Pool) acquire(ctx context.Context) (*Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case p.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("all %d connections to the database were in use for as long as this request could wait: %w", p.max, ctx.Err())
	}
	for {
		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			<-p.slots
			return nil, errors.New("the database pool is closed")
		}
		var c *Conn
		if n := len(p.idle); n > 0 {
			c, p.idle = p.idle[n-1], p.idle[:n-1]
		}
		p.mu.Unlock()
		if c == nil {
			break
		}
		if (p.checkAfter > 0 && time.Since(c.lastUsed) < p.checkAfter) || c.Ping(ctx, CancelGrace) == nil {
			return c, nil
		}
		c.Close()
		// The caller gave up before the answer came, which says nothing
		// against the server or the other connections.
		if err := ctx.Err(); err != nil {
			<-p.slots
			return nil, fmt.Errorf("the database did not answer for as long as this request could wait: %w", err)
		}
		// It did not answer: the server went away while it rested. The
		// others rested as long and went to the same server, so they are
		// closed with it and a new one is made. Checking each in turn
		// would hold the caller for as many waits as there are connections
		// when the server has stopped answering without hanging up.
		p.mu.Lock()
		drop := p.idle
		p.idle = nil
		p.mu.Unlock()
		for _, d := range drop {
			d.Close()
		}
		break
	}
	c, err := Connect(ctx, p.cfg)
	if err != nil {
		<-p.slots
		return nil, err
	}
	return c, nil
}

// release gives a connection back. One that failed is closed, and so are
// the resting ones when it was the connection itself that failed: they went
// to the same server and are likely as dead, and the next request should
// not be the one to find that out.
func (p *Pool) release(c *Conn) {
	defer func() { <-p.slots }()
	c.rollback() // does nothing outside a transaction
	c.mu.Lock()
	closed, lost := c.closed, c.lost
	c.mu.Unlock()

	p.mu.Lock()
	var drop []*Conn
	switch {
	case closed && lost:
		drop, p.idle = p.idle, nil
	case closed:
	case p.closed:
		drop = []*Conn{c}
	default:
		p.idle = append(p.idle, c)
	}
	p.mu.Unlock()
	for _, d := range drop {
		d.Close()
	}
}

// Close closes the resting connections and refuses new requests. A
// connection that is out is closed when it comes back.
func (p *Pool) Close() {
	p.mu.Lock()
	idle := p.idle
	p.idle, p.closed = nil, true
	p.mu.Unlock()
	for _, c := range idle {
		c.Close()
	}
}

func (p *Pool) Query(ctx context.Context, sql string, args ...any) (*Rows, error) {
	c, err := p.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer p.release(c)
	return c.Query(ctx, sql, args...)
}

func (p *Pool) Exec(ctx context.Context, sql string, args ...any) (Result, error) {
	rows, err := p.Query(ctx, sql, args...)
	if err != nil {
		return Result{}, err
	}
	return rows.Result, nil
}

func (p *Pool) QueryRow(ctx context.Context, sql string, args ...any) *Row {
	rows, err := p.Query(ctx, sql, args...)
	return &Row{rows: rows, Err: err}
}

// ExecScript runs a file of statements on one connection; see
// Conn.ExecScript. The connection is closed after it and not handed to
// the next request: a file can leave the session changed, as with SET
// search_path, and the request that drew that connection would find its
// tables gone.
func (p *Pool) ExecScript(ctx context.Context, name, sql string) error {
	c, err := p.acquire(ctx)
	if err != nil {
		return err
	}
	defer p.release(c)
	defer c.Close()
	return c.ExecScript(ctx, name, sql)
}

// Tx runs fn in a transaction on one connection; see Conn.tx. Inside fn,
// use the transaction it is given and not the pool: the pool would answer
// on another connection, outside the transaction.
func (p *Pool) Tx(ctx context.Context, fn func(tx *Tx) error) error {
	c, err := p.acquire(ctx)
	if err != nil {
		return err
	}
	defer p.release(c)
	return c.Tx(ctx, fn)
}
