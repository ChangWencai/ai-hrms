package app

import (
	"io"
	"log/slog"
	"testing"

	"example.com/aihr/hrms/internal/ai"
	"example.com/aihr/hrms/internal/platform/config"
)

// TestBuildModelGateway 验证模型网关的装配选择与失败语义。
func TestBuildModelGateway(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("默认走本地规划器", func(t *testing.T) {
		gateway, err := buildModelGateway(config.ModelGateway{Provider: "mock"}, logger)
		if err != nil {
			t.Fatalf("error = %v", err)
		}
		if gateway == nil {
			t.Fatal("gateway is nil")
		}
	})

	t.Run("未配置提供方时也走本地规划器", func(t *testing.T) {
		gateway, err := buildModelGateway(config.ModelGateway{}, logger)
		if err != nil || gateway == nil {
			t.Fatalf("gateway = %v, error = %v", gateway, err)
		}
	})

	t.Run("配置提供方后使用真实网关并带降级", func(t *testing.T) {
		gateway, err := buildModelGateway(config.ModelGateway{
			Provider: "deepseek",
			BaseURL:  "https://api.deepseek.com/v1",
			APIKey:   "sk-test",
			Name:     "deepseek-chat",
		}, logger)
		if err != nil {
			t.Fatalf("error = %v", err)
		}
		// 真实网关被 FallbackGateway 包裹,因此不应是裸的 MockGateway。
		if _, isMock := gateway.(*ai.MockGateway); isMock {
			t.Fatal("expected real gateway wrapped by fallback")
		}
		if _, isFallback := gateway.(*ai.FallbackGateway); !isFallback {
			t.Fatalf("gateway type = %T, want *ai.FallbackGateway", gateway)
		}
	})

	t.Run("配置提供方但缺 base url 时启动失败", func(t *testing.T) {
		if _, err := buildModelGateway(config.ModelGateway{Provider: "deepseek", Name: "m"}, logger); err == nil {
			t.Fatal("expected error when base url missing")
		}
	})

	t.Run("配置提供方但缺模型名时启动失败", func(t *testing.T) {
		if _, err := buildModelGateway(config.ModelGateway{Provider: "deepseek", BaseURL: "https://x/v1"}, logger); err == nil {
			t.Fatal("expected error when model name missing")
		}
	})
}
