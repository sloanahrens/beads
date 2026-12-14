package dolt

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

type pubEvent struct {
	conn       int
	query, arg string
}

// pubDriver records each statement and transaction boundary per connection.
type pubDriver struct {
	mu     sync.Mutex
	wisp   bool
	fail   string
	next   int
	events []pubEvent
}

func (d *pubDriver) Open(string) (driver.Conn, error)             { return d.conn(), nil }
func (d *pubDriver) Connect(context.Context) (driver.Conn, error) { return d.conn(), nil }
func (d *pubDriver) Driver() driver.Driver                        { return d }
func (d *pubDriver) conn() driver.Conn {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.next++
	return &pubConn{d, d.next}
}
func (d *pubDriver) record(id int, q string, args []driver.NamedValue) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.events = append(d.events, pubEvent{id, q, fmt.Sprint(args)})
}

type pubConn struct {
	d  *pubDriver
	id int
}

func (*pubConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("no prepare") }
func (*pubConn) Close() error                        { return nil }
func (c *pubConn) Begin() (driver.Tx, error)         { c.d.record(c.id, "BEGIN", nil); return &pubTx{c}, nil }
func (c *pubConn) QueryContext(_ context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	c.d.record(c.id, q, args)
	switch {
	case strings.Contains(q, "DOLT_ADD") && c.d.fail == "add":
		return nil, errors.New("injected dolt add failure")
	case strings.Contains(q, "DOLT_COMMIT") && c.d.fail == "commit":
		return nil, errors.New("injected dolt commit failure")
	case strings.Contains(q, "dolt_status WHERE staged = 1"),
		strings.Contains(q, "SELECT 1 FROM wisps WHERE id = ?") && c.d.wisp:
		return &dependencyCommitBoundaryRows{columns: []string{"value"}, values: [][]driver.Value{{int64(1)}}}, nil
	}
	return &dependencyCommitBoundaryRows{columns: []string{"value"}}, nil
}
func (c *pubConn) ExecContext(_ context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	c.d.record(c.id, q, args)
	return driver.RowsAffected(1), nil
}

type pubTx struct{ c *pubConn }

func (t *pubTx) Commit() error   { t.c.d.record(t.c.id, "COMMIT", nil); return nil }
func (t *pubTx) Rollback() error { t.c.d.record(t.c.id, "ROLLBACK", nil); return nil }

func TestCommitPublicationLabels(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, op string
		wisp     bool
		fail     string
		wantErr  string
		wantPubs int
	}{
		{"AddLabel/non-wisp", "add", false, "", "", 3},
		{"RemoveLabel/non-wisp", "remove", false, "", "", 3},
		{"AddLabel/wisp", "add", true, "", "", 0},
		{"RemoveLabel/wisp", "remove", true, "", "", 0},
		{"AddLabel/dolt-add-fails", "add", false, "add", "dolt add events", 0},
		{"RemoveLabel/dolt-commit-fails", "remove", false, "commit", "dolt commit", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := &pubDriver{wisp: tc.wisp, fail: tc.fail}
			store := &DoltStore{db: sql.OpenDB(d)}
			t.Cleanup(func() { _ = store.db.Close() })
			const id = "commit-pub-issue"
			var err error
			if tc.op == "add" {
				err = store.AddLabel(t.Context(), id, "bug", "alice")
			} else {
				err = store.RemoveLabel(t.Context(), id, "bug", "alice")
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("%s() error = %v, want containing %q", tc.name, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("label %s error = %v", tc.op, err)
			}
			d.mu.Lock()
			events := append([]pubEvent(nil), d.events...)
			d.mu.Unlock()
			commitIdx, txConn := -1, -1
			for i, e := range events {
				if e.query == "COMMIT" {
					commitIdx, txConn = i, e.conn
				}
			}
			if commitIdx < 0 {
				t.Fatal("no transaction COMMIT recorded")
			}
			var pub []pubEvent
			for i, e := range events {
				if !strings.Contains(e.query, "DOLT_ADD") && !strings.Contains(e.query, "DOLT_COMMIT") {
					continue
				}
				if i > commitIdx || e.conn != txConn {
					t.Fatalf("publication %q on conn %d at %d outside tx conn %d before commit at %d",
						e.query, e.conn, i, txConn, commitIdx)
				}
				pub = append(pub, e)
			}
			if len(pub) != tc.wantPubs {
				t.Fatalf("publications = %d, want %d: %+v", len(pub), tc.wantPubs, pub)
			}
			if tc.wisp {
				return
			}
			want := []struct{ query, arg string }{
				{"DOLT_ADD", "events"}, {"DOLT_ADD", "labels"},
				{"DOLT_COMMIT", "bd: label " + tc.op + " " + id},
			}
			for i, w := range want {
				if !strings.Contains(pub[i].query, w.query) || !strings.Contains(pub[i].arg, w.arg) {
					t.Errorf("publication[%d] = %q arg %q, want %s containing %q",
						i, pub[i].query, pub[i].arg, w.query, w.arg)
				}
			}
		})
	}
}
