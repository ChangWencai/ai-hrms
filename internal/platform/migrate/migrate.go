// Package migrate applies ordered SQL migrations and records them.
//
// 与 docker-entrypoint-initdb.d 的区别:后者只在**首次建库**时执行,
// 无法对已有数据的环境做增量演进。本执行器维护 schema_migrations 版本表,
// 按序号顺序执行未应用的迁移,并检测已应用文件的篡改(校验和不一致即失败)。
package migrate

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gorm.io/gorm"
)

// Migration is one ordered SQL file.
type Migration struct {
	Version  string
	Name     string
	Path     string
	Checksum string
	SQL      string
}

// Applied records one executed migration.
type Applied struct {
	Version   string `gorm:"column:version;primaryKey;size:16"`
	Name      string `gorm:"column:name;size:128;not null"`
	Checksum  string `gorm:"column:checksum;size:64;not null"`
	AppliedAt string `gorm:"column:applied_at;size:32;not null"`
}

// TableName binds the tracking table.
func (Applied) TableName() string { return "schema_migrations" }

// Result summarises one run.
type Result struct {
	Applied []string
	Skipped []string
	Pending []string
	DryRun  bool
}

// Load reads migration files from dir, sorted by version.
func Load(dir string) ([]Migration, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("could not read migrations dir: %w", err)
	}
	seen := map[string]string{}
	migrations := make([]Migration, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		version, name, ok := splitName(entry.Name())
		if !ok {
			return nil, fmt.Errorf("migration %q must be named <version>_<name>.sql", entry.Name())
		}
		if existing, dup := seen[version]; dup {
			return nil, fmt.Errorf("duplicate migration version %s in %q and %q", version, existing, entry.Name())
		}
		seen[version] = entry.Name()
		path := filepath.Join(dir, entry.Name())
		body, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil, fmt.Errorf("could not read %s: %w", entry.Name(), readErr)
		}
		sum := sha256.Sum256(body)
		migrations = append(migrations, Migration{
			Version: version, Name: name, Path: path,
			Checksum: hex.EncodeToString(sum[:]), SQL: string(body),
		})
	}
	sort.Slice(migrations, func(i, j int) bool { return migrations[i].Version < migrations[j].Version })
	return migrations, nil
}

// splitName parses "0012_performance_interview_notes.sql".
func splitName(filename string) (version, name string, ok bool) {
	trimmed := strings.TrimSuffix(filename, ".sql")
	index := strings.Index(trimmed, "_")
	if index <= 0 || index == len(trimmed)-1 {
		return "", "", false
	}
	return trimmed[:index], trimmed[index+1:], true
}

// Apply runs pending migrations against the database.
//
// baseline 为 true 时只登记版本、不执行 SQL,用于那些已经通过 initdb 建好的
// 存量环境;dryRun 只报告将做什么。
func Apply(db *gorm.DB, migrations []Migration, baseline, dryRun bool) (Result, error) {
	if db == nil {
		return Result{}, errors.New("migrate requires a database")
	}
	result := Result{DryRun: dryRun}
	if err := db.AutoMigrate(&Applied{}); err != nil {
		return result, fmt.Errorf("could not create schema_migrations: %w", err)
	}
	applied := map[string]Applied{}
	var records []Applied
	if err := db.Find(&records).Error; err != nil {
		return result, fmt.Errorf("could not read schema_migrations: %w", err)
	}
	for _, record := range records {
		applied[record.Version] = record
	}
	for _, migration := range migrations {
		record, done := applied[migration.Version]
		if done {
			// 已执行的文件被改动意味着代码与数据库结构不一致,必须人工介入。
			if record.Checksum != migration.Checksum {
				return result, fmt.Errorf(
					"migration %s was modified after being applied (checksum mismatch)", migration.Version)
			}
			result.Skipped = append(result.Skipped, migration.Version)
			continue
		}
		result.Pending = append(result.Pending, migration.Version)
		if dryRun {
			continue
		}
		if !baseline {
			if err := execute(db, migration.SQL); err != nil {
				return result, fmt.Errorf("migration %s failed: %w", migration.Version, err)
			}
		}
		statement := Applied{
			Version: migration.Version, Name: migration.Name,
			Checksum: migration.Checksum, AppliedAt: nowString(),
		}
		if err := db.Create(&statement).Error; err != nil {
			return result, fmt.Errorf("could not record migration %s: %w", migration.Version, err)
		}
		result.Applied = append(result.Applied, migration.Version)
	}
	return result, nil
}

// execute runs the statements in one migration file.
//
// MySQL 的 DDL 无法回滚,因此逐条执行并在失败时立即返回,由调用方人工处理。
func execute(db *gorm.DB, script string) error {
	for _, statement := range splitStatements(script) {
		if err := db.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

// splitStatements splits a SQL script on statement terminators at line ends,
// ignoring blank lines and full-line comments.
func splitStatements(script string) []string {
	lines := strings.Split(script, "\n")
	statements := make([]string, 0, len(lines))
	current := strings.Builder{}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "--") {
			continue
		}
		current.WriteString(line)
		current.WriteString("\n")
		if strings.HasSuffix(trimmed, ";") {
			statement := strings.TrimSpace(current.String())
			statements = append(statements, strings.TrimSuffix(statement, ";"))
			current.Reset()
		}
	}
	if tail := strings.TrimSpace(current.String()); tail != "" {
		statements = append(statements, strings.TrimSuffix(tail, ";"))
	}
	return statements
}
