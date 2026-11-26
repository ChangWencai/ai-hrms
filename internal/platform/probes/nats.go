package probes

import (
	"errors"
	"time"

	"example.com/aihr/hrms/internal/platform/config"
	"github.com/nats-io/nats.go"
)

func ConnectNATS(cfg config.Config, name string) (*nats.Conn, error) {
	connection, err := nats.Connect(
		cfg.NATSAddress,
		nats.Token(cfg.NATSToken),
		nats.Name(name),
		nats.Timeout(config.ConnectTimeout),
		nats.ReconnectWait(time.Second),
		nats.MaxReconnects(5),
	)
	if err != nil {
		return nil, errors.New("could not connect to NATS")
	}
	return connection, nil
}
