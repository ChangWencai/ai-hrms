package ratelimit

import "errors"

// ErrNilClient is returned when a Redis limiter is built without a client.
var ErrNilClient = errors.New("ratelimit requires a redis client")
