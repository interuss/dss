package repos

import (
	"context"
	"time"
)

// Clock is the repo's source for current time, so that time-dependent operations use the same clock as the store.
type Clock interface {
	Now(ctx context.Context) time.Time
}
