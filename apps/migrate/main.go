package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"

	"example.com/aihr/hrms/internal/platform/config"
	"example.com/aihr/hrms/internal/platform/migrate"
	"example.com/aihr/hrms/internal/platform/store"
)

// migrate 是生产环境的数据库迁移入口。
//
// 与 docker-entrypoint-initdb.d 不同:后者只在首次建库时执行,无法对已有数据的
// 环境做增量演进。本命令维护 schema_migrations 版本表,按序执行未应用的迁移。
//
// 用法:
//
//	apps/migrate -dir migrations            # 按序执行未应用迁移
//	apps/migrate -dir migrations -dry-run   # 只报告将执行哪些
//	apps/migrate -dir migrations -baseline-through 0016 # 验证并登记由 initdb 装好的版本
func main() {
	dir := flag.String("dir", "migrations", "migration directory")
	initial := flag.String("initial-schema", "docs/ai-native-hr/DATABASE_SCHEMA.sql", "initial MySQL schema file")
	dryRun := flag.Bool("dry-run", false, "report pending migrations without applying")
	baseline := flag.String("baseline-through", "", "verify and record already-installed schema through this exact version")
	flag.Parse()

	if err := run(context.Background(), *dir, *initial, *dryRun, *baseline); err != nil {
		slog.Error("migration failed", "error", err.Error())
		os.Exit(1)
	}
}

func run(ctx context.Context, dir, initial string, dryRun bool, baseline string) error {
	cfg := config.Config{
		MySQLAddress:  os.Getenv("HR_MYSQL_ADDR"),
		MySQLDatabase: os.Getenv("HR_MYSQL_DATABASE"),
		MySQLUser:     os.Getenv("HR_MIGRATE_MYSQL_USER"),
		MySQLPassword: os.Getenv("HR_MIGRATE_MYSQL_PASSWORD"),
	}
	if _, _, err := net.SplitHostPort(cfg.MySQLAddress); err != nil {
		return fmt.Errorf("HR_MYSQL_ADDR must be host:port")
	}
	if cfg.MySQLDatabase == "" || strings.ContainsAny(cfg.MySQLDatabase, " ;'\"") ||
		cfg.MySQLUser == "" || cfg.MySQLPassword == "" {
		return fmt.Errorf("HR_MYSQL_DATABASE, HR_MIGRATE_MYSQL_USER and HR_MIGRATE_MYSQL_PASSWORD are required")
	}
	connections, err := store.OpenMySQLForMigration(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = connections.Close() }()

	migrations, err := migrate.Load(dir)
	if err != nil {
		return err
	}
	base, err := migrate.LoadBaseline(initial)
	if err != nil {
		return err
	}
	for _, migration := range migrations {
		if migration.Version <= base.Version {
			return fmt.Errorf("migration %q conflicts with the initial schema", migration.Version)
		}
	}
	result, err := migrate.Apply(connections.DB.WithContext(ctx), append([]migrate.Migration{base}, migrations...), baseline, dryRun)
	if err != nil {
		return err
	}
	if dryRun {
		fmt.Printf("dry-run: %d pending, %d already applied\n", len(result.Pending), len(result.Skipped))
		for _, version := range result.Pending {
			fmt.Println("  pending:", version)
		}
		return nil
	}
	fmt.Printf("applied %d migration(s), skipped %d\n", len(result.Applied), len(result.Skipped))
	for _, version := range result.Applied {
		fmt.Println("  applied:", version)
	}
	return nil
}
