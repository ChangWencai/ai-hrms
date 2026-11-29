// Package store owns database and cache client lifecycles. Production uses
// MySQL and Redis; the embedded profile uses SQLite and an in-process cache so
// the API can run and be tested without external infrastructure.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/config"
	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/mysql"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Connections holds opened shared clients.
type Connections struct {
	DB      *gorm.DB
	SQL     *sql.DB
	Redis   *redis.Client
	Dialect string
}

// Open opens the configured database and cache clients.
func Open(ctx context.Context, cfg config.Config) (*Connections, error) {
	var connections *Connections
	var err error
	switch cfg.DBDriver {
	case config.DriverSQLite:
		connections, err = OpenSQLite(cfg.SQLitePath)
	default:
		connections, err = OpenMySQL(ctx, cfg)
	}
	if err != nil {
		return nil, err
	}
	if cfg.CacheDriver == config.DriverRedis {
		client := redis.NewClient(&redis.Options{
			Addr:         cfg.RedisAddress,
			Password:     cfg.RedisPassword,
			DialTimeout:  config.ConnectTimeout,
			ReadTimeout:  2 * time.Second,
			WriteTimeout: 2 * time.Second,
			PoolSize:     20,
		})
		if err := client.Ping(ctx).Err(); err != nil {
			_ = connections.Close()
			return nil, errors.New("could not connect to Redis")
		}
		connections.Redis = client
	}
	return connections, nil
}

// OpenMySQL opens a MySQL connection pool with UTC sessions.
func OpenMySQL(ctx context.Context, cfg config.Config) (*Connections, error) {
	return openMySQL(ctx, cfg, 5*time.Second)
}

// OpenMySQLForMigration allows DDL to run longer than a request query.
func OpenMySQLForMigration(ctx context.Context, cfg config.Config) (*Connections, error) {
	return openMySQL(ctx, cfg, 5*time.Minute)
}

func openMySQL(ctx context.Context, cfg config.Config, readTimeout time.Duration) (*Connections, error) {
	address, err := net.ResolveTCPAddr("tcp", cfg.MySQLAddress)
	if err != nil {
		return nil, errors.New("invalid MySQL address")
	}
	driverConfig := mysqlDriver.Config{
		User:         cfg.MySQLUser,
		Passwd:       cfg.MySQLPassword,
		Net:          "tcp",
		Addr:         address.String(),
		DBName:       cfg.MySQLDatabase,
		ParseTime:    true,
		Loc:          time.UTC,
		Timeout:      config.ConnectTimeout,
		ReadTimeout:  readTimeout,
		WriteTimeout: 5 * time.Second,
		Params:       map[string]string{"time_zone": "'+00:00'"},
	}
	db, err := gorm.Open(mysql.New(mysql.Config{DSN: driverConfig.FormatDSN()}), &gorm.Config{
		Logger:                 logger.Default.LogMode(logger.Silent),
		SkipDefaultTransaction: true,
	})
	if err != nil {
		return nil, errors.New("could not initialize MySQL client")
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, errors.New("could not initialize SQL pool")
	}
	sqlDB.SetMaxOpenConns(20)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, errors.New("could not connect to MySQL")
	}
	return &Connections{DB: db, SQL: sqlDB, Dialect: config.DriverMySQL}, nil
}

// OpenSQLite opens the embedded development database. It is intended for local
// development and tests only; production schema changes use ordered SQL
// migrations against MySQL.
func OpenSQLite(path string) (*Connections, error) {
	if path == "" {
		return nil, errors.New("sqlite path is required")
	}
	dsn := path
	separator := "?"
	if strings.Contains(path, "?") {
		separator = "&"
	}
	dsn += separator + "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	if !strings.Contains(path, "mode=memory") && path != ":memory:" {
		dsn += "&_pragma=journal_mode(WAL)"
	}
	if path == ":memory:" {
		dsn = "file::memory:?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	}
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger:                 logger.Default.LogMode(logger.Silent),
		SkipDefaultTransaction: true,
	})
	if err != nil {
		return nil, fmt.Errorf("could not initialize SQLite client: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, errors.New("could not initialize SQLite pool")
	}
	// In-memory SQLite databases are per-connection, so they must use exactly
	// one connection. File databases use WAL with a small pool so a read inside
	// an open write transaction cannot block on the only connection.
	if strings.Contains(path, ":memory:") {
		sqlDB.SetMaxOpenConns(1)
	} else {
		sqlDB.SetMaxOpenConns(4)
		sqlDB.SetMaxIdleConns(2)
	}
	return &Connections{DB: db, SQL: sqlDB, Dialect: config.DriverSQLite}, nil
}

// Close releases all opened clients.
func (c *Connections) Close() error {
	if c == nil {
		return nil
	}
	var closeErr error
	if c.Redis != nil {
		if err := c.Redis.Close(); err != nil {
			closeErr = err
		}
	}
	if c.SQL != nil {
		if err := c.SQL.Close(); err != nil {
			closeErr = errors.Join(closeErr, err)
		}
	}
	return closeErr
}
