package ai

import (
	"context"
	"errors"
	"log/slog"
)

var errNilGateway = errors.New("gateway is required")

// FallbackGateway supports a fallback for local planners. Remote model errors
// and cancelled requests must reach the runner so it can record a failed run.
type FallbackGateway struct {
	primary  ModelGateway
	fallback ModelGateway
	log      *slog.Logger
}

// NewFallbackGateway wraps the primary gateway with a deterministic fallback.
func NewFallbackGateway(primary, fallback ModelGateway, log *slog.Logger) (*FallbackGateway, error) {
	if primary == nil || fallback == nil {
		return nil, errNilGateway
	}
	if log == nil {
		log = slog.Default()
	}
	return &FallbackGateway{primary: primary, fallback: fallback, log: log}, nil
}

// Plan delegates to the primary gateway and falls back only on local planner errors.
func (g *FallbackGateway) Plan(ctx context.Context, request PlanRequest) (PlanResponse, error) {
	plan, err := g.primary.Plan(ctx, request)
	if err == nil {
		return plan, nil
	}
	var remoteErr modelFailure
	if errors.As(err, &remoteErr) || ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return PlanResponse{}, err
	}
	g.log.Warn("local model gateway failed; trying the fallback planner")
	return g.fallback.Plan(ctx, request)
}
