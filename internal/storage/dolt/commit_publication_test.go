package dolt

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	mysql "github.com/go-sql-driver/mysql"
	"github.com/steveyegge/beads/internal/storage"
	"github.com/steveyegge/beads/internal/types"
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
	case strings.Contains(q, "DOLT_COMMIT") && c.d.fail == "reject":
		return nil, &mysql.MySQLError{Number: 1062, Message: "injected dolt commit rejection"}
	case strings.Contains(q, "dolt_status WHERE staged = 1"),
		strings.Contains(q, "SELECT 1 FROM wisps WHERE id = ?") && c.d.wisp:
		return &dependencyCommitBoundaryRows{columns: []string{"value"}, values: [][]driver.Value{{int64(1)}}}, nil
	case strings.Contains(q, "SELECT EXISTS("):
		return &dependencyCommitBoundaryRows{columns: []string{"exists"}, values: [][]driver.Value{{int64(1)}}}, nil
	case strings.Contains(q, "MAX(created_at)"):
		// No prior comment on the issue: the newest-time read is NULL.
		return &dependencyCommitBoundaryRows{columns: []string{"max"}, values: [][]driver.Value{{nil}}}, nil
	case strings.Contains(q, "SELECT value FROM config") && len(args) > 0 && args[0].Value == "issue_prefix":
		return &dependencyCommitBoundaryRows{columns: []string{"value"}, values: [][]driver.Value{{"tst"}}}, nil
	case strings.Contains(q, "COUNT(*)"):
		// No existing row shares a generated ID, so the mint takes its first candidate.
		return &dependencyCommitBoundaryRows{columns: []string{"count"}, values: [][]driver.Value{{int64(0)}}}, nil
	case strings.Contains(q, "SELECT issue_type FROM"):
		return &dependencyCommitBoundaryRows{columns: []string{"issue_type"}, values: [][]driver.Value{{"task"}}}, nil
	case strings.Contains(q, "SELECT type, metadata FROM"):
		return &dependencyCommitBoundaryRows{columns: []string{"type", "metadata"}, values: [][]driver.Value{{"related", "{}"}}}, nil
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

// txPublications returns the DOLT_ADD and DOLT_COMMIT statements, each of
// which must run on the transaction's connection before its COMMIT.
func txPublications(t *testing.T, d *pubDriver) []pubEvent {
	t.Helper()
	d.mu.Lock()
	events := append([]pubEvent(nil), d.events...)
	d.mu.Unlock()
	commit := slices.IndexFunc(events, func(e pubEvent) bool { return e.query == "COMMIT" })
	if commit < 0 {
		t.Fatal("no transaction COMMIT recorded")
	}
	var pub []pubEvent
	for i, e := range events {
		if !strings.Contains(e.query, "DOLT_ADD") && !strings.Contains(e.query, "DOLT_COMMIT") {
			continue
		}
		if i > commit || e.conn != events[commit].conn {
			t.Fatalf("publication %q at %d on conn %d is not before commit %d on conn %d", e.query, i, e.conn, commit, events[commit].conn)
		}
		pub = append(pub, e)
	}
	return pub
}

func TestCommitPublicationDependencies(t *testing.T) {
	t.Parallel()
	const from, to = "commit-pub-dep-source", "commit-pub-dep-target"
	for _, tc := range []struct {
		name, op string
		emit     bool
		wisp     bool
		fail     string
		wantErr  string
		wantAdds []string
	}{
		{"AddDependency/non-wisp", "add", false, false, "", "", []string{"dependencies"}},
		{"AddDependency/emit-event", "add", true, false, "", "", []string{"dependencies", "events"}},
		{"RemoveDependency/non-wisp", "remove", false, false, "", "", []string{"dependencies"}},
		{"RemoveDependency/emit-event", "remove", true, false, "", "", []string{"dependencies", "events"}},
		{"AddDependency/wisp", "add", false, true, "", "", nil},
		{"RemoveDependency/wisp", "remove", false, true, "", "", nil},
		{"AddDependency/dolt-add-fails", "add", false, false, "add", "dolt add dependencies", nil},
		{"RemoveDependency/dolt-commit-fails", "remove", false, false, "commit", "dolt commit", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := &pubDriver{wisp: tc.wisp, fail: tc.fail}
			store := &DoltStore{db: sql.OpenDB(d)}
			t.Cleanup(func() { _ = store.db.Close() })
			wantMsg := "dependency: remove " + from + " -> " + to
			var err error
			if tc.op == "add" {
				wantMsg = "dependency: add related " + from + " -> " + to
				err = store.AddDependencyWithOptions(t.Context(), &types.Dependency{IssueID: from, DependsOnID: to, Type: types.DepRelated}, "alice", storage.DependencyAddOptions{EmitEvent: tc.emit})
			} else {
				err = store.RemoveDependencyWithOptions(t.Context(), from, to, "alice", storage.DependencyRemoveOptions{EmitEvent: tc.emit})
			}
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("%s error = %v, want containing %q", tc.op, err, tc.wantErr)
			}
			if tc.wantErr != "" {
				return
			}
			pub := txPublications(t, d)
			if tc.wisp {
				if len(pub) != 0 {
					t.Fatalf("wisp dependency published %+v, want none", pub)
				}
				return
			}
			if len(pub) != len(tc.wantAdds)+1 {
				t.Fatalf("publications = %+v, want %d DOLT_ADDs then DOLT_COMMIT", pub, len(tc.wantAdds))
			}
			for i, table := range tc.wantAdds {
				if !strings.Contains(pub[i].query, "DOLT_ADD") || !strings.Contains(pub[i].arg, table) {
					t.Errorf("publication[%d] = %q arg %q, want DOLT_ADD of %s", i, pub[i].query, pub[i].arg, table)
				}
			}
			last := pub[len(pub)-1]
			if !strings.Contains(last.query, "DOLT_COMMIT") || !strings.Contains(last.arg, wantMsg) {
				t.Errorf("final publication = %q arg %q, want DOLT_COMMIT with %q", last.query, last.arg, wantMsg)
			}
		})
	}
}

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
			pub := txPublications(t, d)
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

// countStatements counts the recorded statements whose text contains sub.
func countStatements(d *pubDriver, sub string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, e := range d.events {
		if strings.Contains(e.query, sub) {
			n++
		}
	}
	return n
}

func TestCommitPublicationComments(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, op      string
		wisp          bool
		fail          string
		wantErr       string
		wantPubs      int
		indeterminate bool
	}{
		{"AddIssueComment/non-wisp", "add", false, "", "", 2, false},
		{"ImportIssueComment/non-wisp", "import", false, "", "", 2, false},
		{"AddIssueComment/wisp", "add", true, "", "", 0, false},
		{"ImportIssueComment/wisp", "import", true, "", "", 0, false},
		{"AddIssueComment/dolt-add-fails", "add", false, "add", "dolt add comments", 0, false},
		{"AddIssueComment/dolt-commit-fails", "add", false, "commit", "dolt commit", 0, true},
		{"ImportIssueComment/dolt-commit-fails", "import", false, "commit", "dolt commit", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := &pubDriver{wisp: tc.wisp, fail: tc.fail}
			store := &DoltStore{db: sql.OpenDB(d)}
			t.Cleanup(func() { _ = store.db.Close() })
			const id = "commit-pub-comment-issue"
			var err error
			if tc.op == "add" {
				_, err = store.AddIssueComment(t.Context(), id, "alice", "looks good")
			} else {
				_, err = store.ImportIssueComment(t.Context(), id, "alice", "looks good", time.Now())
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("comment %s error = %v, want containing %q", tc.op, err, tc.wantErr)
				}
				if tc.indeterminate {
					if !errors.Is(err, ErrCommitIndeterminate) {
						t.Fatalf("comment %s error = %v, want ErrCommitIndeterminate", tc.op, err)
					}
					if n := countStatements(d, "INSERT INTO comments"); n != 1 {
						t.Fatalf("comment %s inserted %d times, want exactly once", tc.op, n)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("comment %s error = %v", tc.op, err)
			}
			pub := txPublications(t, d)
			if len(pub) != tc.wantPubs {
				t.Fatalf("publications = %d, want %d: %+v", len(pub), tc.wantPubs, pub)
			}
			if tc.wisp {
				return
			}
			want := []struct{ query, arg string }{
				{"DOLT_ADD", "comments"},
				{"DOLT_COMMIT", "bd: comment " + id},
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

func newCreateStore(t *testing.T, fail string, ephemeral bool) (*pubDriver, *DoltStore, *types.Issue) {
	t.Helper()
	d := &pubDriver{fail: fail}
	store := &DoltStore{db: sql.OpenDB(d)}
	t.Cleanup(func() { _ = store.db.Close() })
	return d, store, &types.Issue{Title: "commit pub create", Status: types.StatusOpen, Priority: 2, IssueType: types.TypeTask, Ephemeral: ephemeral}
}

func TestCommitPublicationCreate(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		ephemeral bool
	}{{"CreateIssue/non-wisp", false}, {"CreateIssue/wisp", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d, store, issue := newCreateStore(t, "", tc.ephemeral)
			if err := store.CreateIssue(t.Context(), issue, "alice"); err != nil {
				t.Fatalf("create error = %v", err)
			}
			pub := txPublications(t, d)
			if tc.ephemeral {
				if n := countStatements(d, "DOLT_COMMIT"); n != 0 || len(pub) != 0 {
					t.Fatalf("wisp create sent %d DOLT_COMMIT and publications %+v, want none", n, pub)
				}
				return
			}
			last, want := pub[len(pub)-1], "bd: create "+issue.ID
			if len(pub) < 2 || !strings.Contains(pub[0].query, "DOLT_ADD") ||
				!strings.Contains(last.query, "DOLT_COMMIT") || !strings.Contains(last.arg, want) {
				t.Fatalf("publications = %+v, want DOLT_ADDs then DOLT_COMMIT with %q", pub, want)
			}
		})
	}
}

func TestCommitPublicationCreateRejected(t *testing.T) {
	t.Parallel()
	_, store, issue := newCreateStore(t, "reject", false)
	var mysqlErr *mysql.MySQLError
	if err := store.CreateIssue(t.Context(), issue, "alice"); !errors.As(err, &mysqlErr) || issue.ID != "" {
		t.Fatalf("create error = %v, ID %q; want the server's *mysql.MySQLError and an unset ID", err, issue.ID)
	}
}

func TestCommitPublicationCreateIndeterminate(t *testing.T) {
	t.Parallel()
	d, store, issue := newCreateStore(t, "commit", false)
	if err := store.CreateIssue(t.Context(), issue, "alice"); !errors.Is(err, ErrCommitIndeterminate) || issue.ID == "" {
		t.Fatalf("create error = %v, ID %q; want ErrCommitIndeterminate and the ID kept", err, issue.ID)
	}
	if n := countStatements(d, "INSERT INTO issues"); n != 1 {
		t.Fatalf("issue inserted %d times, want exactly once", n)
	}
}

func newBatchCreateStore(t *testing.T, fail string) (*pubDriver, *DoltStore, []*types.Issue) {
	t.Helper()
	d := &pubDriver{fail: fail}
	store := &DoltStore{db: sql.OpenDB(d)}
	t.Cleanup(func() { _ = store.db.Close() })
	issues := []*types.Issue{
		{Title: "commit pub batch one", Status: types.StatusOpen, Priority: 2, IssueType: types.TypeTask},
		{Title: "commit pub batch two", Status: types.StatusOpen, Priority: 2, IssueType: types.TypeTask},
	}
	return d, store, issues
}

func TestCommitPublicationBatchCreate(t *testing.T) {
	t.Parallel()
	d, store, issues := newBatchCreateStore(t, "")
	if err := store.CreateIssues(t.Context(), issues, "alice"); err != nil {
		t.Fatalf("batch create error = %v", err)
	}
	pub := txPublications(t, d)
	last, want := pub[len(pub)-1], "bd: create 2 issue(s)"
	if len(pub) < 3 || !strings.Contains(pub[0].query, "DOLT_ADD") ||
		!strings.Contains(pub[len(pub)-2].query, "DOLT_ADD") ||
		!strings.Contains(last.query, "DOLT_COMMIT") || !strings.Contains(last.arg, want) {
		t.Fatalf("publications = %+v, want DOLT_ADDs then DOLT_COMMIT with %q", pub, want)
	}
}

func TestCommitPublicationBatchCreateRejected(t *testing.T) {
	t.Parallel()
	_, store, issues := newBatchCreateStore(t, "reject")
	var mysqlErr *mysql.MySQLError
	if err := store.CreateIssues(t.Context(), issues, "alice"); !errors.As(err, &mysqlErr) {
		t.Fatalf("batch create error = %v, want the server's *mysql.MySQLError", err)
	}
	for i, issue := range issues {
		if issue.ID != "" {
			t.Fatalf("issues[%d].ID = %q after rejected publication, want unset", i, issue.ID)
		}
	}
}

func TestCommitPublicationBatchCreateIndeterminate(t *testing.T) {
	t.Parallel()
	d, store, issues := newBatchCreateStore(t, "commit")
	if err := store.CreateIssues(t.Context(), issues, "alice"); !errors.Is(err, ErrCommitIndeterminate) {
		t.Fatalf("batch create error = %v, want ErrCommitIndeterminate", err)
	}
	for i, issue := range issues {
		if issue.ID == "" {
			t.Fatalf("issues[%d].ID is unset; want the ID kept", i)
		}
	}
	if n := countStatements(d, "INSERT INTO issues"); n != len(issues) {
		t.Fatalf("issues inserted %d times, want exactly once per issue", n)
	}
}
