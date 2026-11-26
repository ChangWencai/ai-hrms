package main

import (
	"log/slog"
	"os"

	"example.com/aihr/hrms/internal/platform/service"
)

func main() {
	if err := service.Run("gateway-api", false); err != nil {
		slog.Error("service stopped", "service", "gateway-api", "error", err.Error())
		os.Exit(1)
	}
}
