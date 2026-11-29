package migrate

import (
	"os"
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"example.com/aihr/hrms/internal/platform/store"
)

func newDB(t *testing.T) *gorm.DB {
	t.Helper()
	connections, err := store.OpenSQLite(t.TempDir() + "/migrate.db")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { _ = connections.Close() })
	return connections.DB
}

func writeMigration(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

// TestLoadSortsByVersion 验证按版本号排序且校验和稳定。
func TestLoadSortsByVersion(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "0010_second.sql", "CREATE TABLE b (id INTEGER);")
	writeMigration(t, dir, "0002_first.sql", "CREATE TABLE a (id INTEGER);")
	migrations, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(migrations) != 2 || migrations[0].Version != "0002" || migrations[1].Version != "0010" {
		t.Fatalf("order = %+v", migrations)
	}
	if migrations[0].Checksum == "" || migrations[0].Name != "first" {
		t.Fatalf("migration = %+v", migrations[0])
	}
}

// TestLoadRejectsDuplicateVersion 验证版本号重复时报错。
func TestLoadRejectsDuplicateVersion(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "0002_a.sql", "SELECT 1;")
	writeMigration(t, dir, "0002_b.sql", "SELECT 1;")
	if _, err := Load(dir); err == nil {
		t.Fatal("expected duplicate version error")
	}
}

// TestApplyRunsOnce 验证迁移只执行一次,重复执行为跳过。
func TestApplyRunsOnce(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "0002_create.sql", "CREATE TABLE demo (id INTEGER);")
	migrations, _ := Load(dir)
	db := newDB(t)

	result, err := Apply(db, migrations, "", false)
	if err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if len(result.Applied) != 1 {
		t.Fatalf("applied = %v", result.Applied)
	}
	result, err = Apply(db, migrations, "", false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if len(result.Applied) != 0 || len(result.Skipped) != 1 {
		t.Fatalf("second run = %+v", result)
	}
}

// TestApplyDetectsModifiedMigration 验证已应用文件被改后执行失败。
func TestApplyDetectsModifiedMigration(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "0002_create.sql", "CREATE TABLE demo (id INTEGER);")
	migrations, _ := Load(dir)
	db := newDB(t)
	if _, err := Apply(db, migrations, "", false); err != nil {
		t.Fatalf("apply: %v", err)
	}
	writeMigration(t, dir, "0002_create.sql", "CREATE TABLE demo (id INTEGER, extra INTEGER);")
	modified, _ := Load(dir)
	if _, err := Apply(db, modified, "", false); err == nil {
		t.Fatal("expected checksum mismatch error")
	}
}

func TestAdoptRejectsMissingSchemaAndDoesNotWriteMigrationHistory(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "0002_create.sql", "CREATE TABLE demo (id INTEGER);")
	migrations, _ := Load(dir)
	db := newDB(t)
	if _, err := Apply(db, migrations, "0002", false); err == nil {
		t.Fatal("expected missing schema error")
	}
	if db.Migrator().HasTable(&Applied{}) || db.Migrator().HasTable("demo") {
		t.Fatal("failed adoption must leave the database untouched")
	}
}

func TestAdoptVerifiesInstalledVersionsAndAppliesLaterOnes(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "0002_create.sql", "CREATE TABLE demo (id INTEGER);")
	writeMigration(t, dir, "0003_alter.sql", "ALTER TABLE demo ADD COLUMN info TEXT;")
	migrations, _ := Load(dir)
	db := newDB(t)
	if err := db.Exec("CREATE TABLE demo (id INTEGER)").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(db, migrations, "0003", false); err == nil {
		t.Fatal("adoption must reject a missing ALTER effect")
	}
	result, err := Apply(db, migrations, "0002", false)
	if err != nil || len(result.Applied) != 2 || !db.Migrator().HasColumn("demo", "info") {
		t.Fatalf("adoption and upgrade: result=%+v, err=%v", result, err)
	}
}

// TestApplyDryRunChangesNothing 验证 dry-run 不写库。
func TestApplyDryRunChangesNothing(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "0002_create.sql", "CREATE TABLE demo (id INTEGER);")
	migrations, _ := Load(dir)
	db := newDB(t)
	result, err := Apply(db, migrations, "", true)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if len(result.Pending) != 1 || len(result.Applied) != 0 {
		t.Fatalf("result = %+v", result)
	}
	if db.Migrator().HasTable("demo") || db.Migrator().HasTable(&Applied{}) {
		t.Fatal("dry-run must not execute SQL or write migration history")
	}
}
