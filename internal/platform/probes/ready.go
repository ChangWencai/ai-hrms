package probes

import (
	"context"
	"database/sql"
	"errors"

	"github.com/nats-io/nats.go"
	"github.com/redis/go-redis/v9"
)

// ErrUnavailable is returned when a required dependency is not ready.
var ErrUnavailable = errors.New("dependency unavailable")

// Dependencies is the set of services required before a process is ready.
// Optional dependencies are nil in the embedded local profile.
type Dependencies struct {
	DB         *sql.DB
	Redis      *redis.Client
	NATS       *nats.Conn
	NeedsDB    bool
	NeedsCache bool
	NeedsNATS  bool
}

// Check verifies connectivity without including endpoint or credential data.
func (d Dependencies) Check(ctx context.Context) error {
	if d.NeedsDB {
		if d.DB == nil || d.DB.PingContext(ctx) != nil {
			return ErrUnavailable
		}
	}
	if d.NeedsCache {
		if d.Redis == nil || d.Redis.Ping(ctx).Err() != nil {
			return ErrUnavailable
		}
	}
	if d.NeedsNATS {
		if d.NATS == nil || d.NATS.Status() != nats.CONNECTED {
			return ErrUnavailable
		}
	}
	return nil
}
