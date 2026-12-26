package dolt

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"
)

type readonlyConnectConnector struct {
	connects int
}

func (c *readonlyConnectConnector) Connect(context.Context) (driver.Conn, error) {
	c.connects++
	return nil, errors.New("unexpected connection")
}

func (c *readonlyConnectConnector) Driver() driver.Driver { return readonlyStubDriver{} }

type readonlyStubDriver struct{}

func (readonlyStubDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("unexpected connection")
}

func TestReadOnlyStoreRefusesVersionControlWrites(t *testing.T) {
	t.Parallel()

	addRemote := func(ctx context.Context, s *DoltStore) error {
		return s.AddRemote(ctx, "origin", "https://example.invalid/repo")
	}
	removeRemote := func(ctx context.Context, s *DoltStore) error {
		return s.RemoveRemote(ctx, "origin")
	}
	tests := []struct {
		name string
		run  []func(context.Context, *DoltStore) error
	}{
		{"dolt push", []func(context.Context, *DoltStore) error{
			func(ctx context.Context, s *DoltStore) error { return s.Push(ctx) },
			func(ctx context.Context, s *DoltStore) error { return s.ForcePush(ctx) },
			func(ctx context.Context, s *DoltStore) error { return s.PushRemote(ctx, "origin", false) },
		}},
		{"dolt pull", []func(context.Context, *DoltStore) error{
			func(ctx context.Context, s *DoltStore) error { return s.Pull(ctx) },
			func(ctx context.Context, s *DoltStore) error { return s.PullRemote(ctx, "origin") },
		}},
		{"dolt remote add", []func(context.Context, *DoltStore) error{addRemote}},
		{"dolt remote remove", []func(context.Context, *DoltStore) error{removeRemote}},
		{"config apply", []func(context.Context, *DoltStore) error{removeRemote, addRemote}},
		{"peer sync", []func(context.Context, *DoltStore) error{
			func(ctx context.Context, s *DoltStore) error { return s.PushTo(ctx, "origin") },
			func(ctx context.Context, s *DoltStore) error { _, err := s.PullFrom(ctx, "origin"); return err },
			func(ctx context.Context, s *DoltStore) error { return s.Fetch(ctx, "origin") },
			func(ctx context.Context, s *DoltStore) error { _, err := s.Sync(ctx, "origin", ""); return err },
		}},
		{"peer add and remove", []func(context.Context, *DoltStore) error{
			func(ctx context.Context, s *DoltStore) error {
				return s.AddFederationPeer(ctx, &FederationPeer{Name: "origin", RemoteURL: "https://example.invalid/repo"})
			},
			func(ctx context.Context, s *DoltStore) error { return s.RemoveFederationPeer(ctx, "origin") },
		}},
		{"vc merge", []func(context.Context, *DoltStore) error{
			func(ctx context.Context, s *DoltStore) error { _, err := s.Merge(ctx, "main"); return err },
			func(ctx context.Context, s *DoltStore) error {
				_, err := s.MergeWithStrategy(ctx, "main", "ours")
				return err
			},
			func(ctx context.Context, s *DoltStore) error { return s.ResolveConflicts(ctx, "issues", "ours") },
			func(ctx context.Context, s *DoltStore) error {
				_, err := s.ResolveConflictRows(ctx, "issues", []string{"bd-1"}, "ours")
				return err
			},
			func(ctx context.Context, s *DoltStore) error { return s.CommitMergeResolution(ctx, "merge") },
		}},
		{"branch", []func(context.Context, *DoltStore) error{
			func(ctx context.Context, s *DoltStore) error { return s.Branch(ctx, "feature") },
			func(ctx context.Context, s *DoltStore) error { return s.Checkout(ctx, "feature") },
		}},
		{"dolt commit", []func(context.Context, *DoltStore) error{
			func(ctx context.Context, s *DoltStore) error { _, err := s.CommitAll(ctx, "commit"); return err },
		}},
		{"vc commit", []func(context.Context, *DoltStore) error{
			func(ctx context.Context, s *DoltStore) error { _, err := s.CommitAll(ctx, "commit"); return err },
		}},
		{"batch flush", []func(context.Context, *DoltStore) error{
			func(ctx context.Context, s *DoltStore) error { _, err := s.CommitPending(ctx, "actor"); return err },
			func(ctx context.Context, s *DoltStore) error { return s.Commit(ctx, "message") },
			func(ctx context.Context, s *DoltStore) error { return s.CommitWithConfig(ctx, "message") },
		}},
		{"backup init", []func(context.Context, *DoltStore) error{
			func(ctx context.Context, s *DoltStore) error {
				return s.BackupAdd(ctx, "default", "file:///tmp/backup")
			},
		}},
		{"backup sync", []func(context.Context, *DoltStore) error{
			func(ctx context.Context, s *DoltStore) error { return s.BackupSync(ctx, "default") },
		}},
		{"backup remove", []func(context.Context, *DoltStore) error{
			func(ctx context.Context, s *DoltStore) error { return s.BackupRemove(ctx, "default") },
		}},
		{"backup restore", []func(context.Context, *DoltStore) error{
			func(ctx context.Context, s *DoltStore) error {
				return s.RestoreDatabase(ctx, "/tmp/backup", true)
			},
		}},
		{"history rewrite", []func(context.Context, *DoltStore) error{
			func(ctx context.Context, s *DoltStore) error { return s.DoltGC(ctx) },
			func(ctx context.Context, s *DoltStore) error { return s.Flatten(ctx) },
			func(ctx context.Context, s *DoltStore) error {
				return s.Compact(ctx, "initial", "boundary", 1, []string{"recent"})
			},
			func(ctx context.Context, s *DoltStore) error {
				_, err := s.PruneRemoteRefs(ctx)
				return err
			},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			connector := &readonlyConnectConnector{}
			store := &DoltStore{db: sql.OpenDB(connector), readOnly: true, connStr: "not-a-dsn"}
			t.Cleanup(func() { _ = store.db.Close() })

			for i, run := range tc.run {
				if err := run(t.Context(), store); !errors.Is(err, ErrStoreReadOnly) {
					t.Fatalf("call %d error = %v, want ErrStoreReadOnly", i, err)
				}
			}
			if connector.connects != 0 {
				t.Fatalf("connections opened = %d, want 0", connector.connects)
			}
		})
	}
}

func TestReadOnlyStoreSweepDefersAllowsCommit(t *testing.T) {
	t.Parallel()

	connector := &readonlyConnectConnector{}
	store := &DoltStore{db: sql.OpenDB(connector), readOnly: true, sweepDefersOnRead: true, connStr: "not-a-dsn"}
	t.Cleanup(func() { _ = store.db.Close() })

	if err := store.Commit(t.Context(), "message"); errors.Is(err, ErrStoreReadOnly) {
		t.Fatalf("Commit error = %v, want not ErrStoreReadOnly when sweepDefersOnRead is set", err)
	}
}
