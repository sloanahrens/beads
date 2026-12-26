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
