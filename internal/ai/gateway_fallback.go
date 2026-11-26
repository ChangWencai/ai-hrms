package ai

import (
	"context"
	"errors"
	"log/slog"
)

var errNilGateway = errors.New("gateway is required")

// FallbackGateway tries the primary model gateway and falls back to a local
// planner when the provider fails, so an outage degrades planning quality instead
// of failing runs. The runtime still enforces tool permissions after planning.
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

// Plan delegates to the primary gateway and degrades to the fallback on error.
func (g *FallbackGateway) Plan(ctx context.Context, request PlanRequest) (PlanResponse, error) {
	plan, err := g.primary.Plan(ctx, request)
	if err == nil {
		return plan, nil
	}
	g.log.Warn("model gateway failed; falling back to the local planner", "error", err.Error())
	return g.fallback.Plan(ctx, request)
}
