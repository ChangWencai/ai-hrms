package main

import (
	"log/slog"
	"os"

	"example.com/aihr/hrms/internal/platform/service"
)

func main() {
	if err := service.Run("event-worker", true); err != nil {
		slog.Error("service stopped", "service", "event-worker", "error", err.Error())
		os.Exit(1)
	}
}
