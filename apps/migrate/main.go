package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"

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
//	apps/migrate -dir migrations -baseline  # 存量库:仅登记版本,不执行 SQL
func main() {
	dir := flag.String("dir", "migrations", "migration directory")
	dryRun := flag.Bool("dry-run", false, "report pending migrations without applying")
	baseline := flag.Bool("baseline", false, "record pending migrations as applied without executing them")
	flag.Parse()

	if err := run(context.Background(), *dir, *dryRun, *baseline); err != nil {
		slog.Error("migration failed", "error", err.Error())
		os.Exit(1)
	}
}

func run(ctx context.Context, dir string, dryRun, baseline bool) error {
	cfg, err := config.FromEnvironment(false)
	if err != nil {
		return err
	}
	connections, err := store.Open(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = connections.Close() }()

	migrations, err := migrate.Load(dir)
	if err != nil {
		return err
	}
	result, err := migrate.Apply(connections.DB, migrations, baseline, dryRun)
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
