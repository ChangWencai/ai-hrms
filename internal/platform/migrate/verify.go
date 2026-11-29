package migrate

import (
	"fmt"
	"regexp"
	"strings"

	"gorm.io/gorm"
)

var (
	createTable = regexp.MustCompile(`(?is)^CREATE TABLE (?:IF NOT EXISTS )?(\w+)\s*\((.*)\)(?:\s+ENGINE\s*=.*)?$`)
	alterTable  = regexp.MustCompile(`(?is)^ALTER TABLE (\w+)\s+(.+)$`)
	identifier  = regexp.MustCompile(`^\w+$`)
)

// verifyInstalled checks the structural effects of the additive baseline and
// migrations. Unsupported SQL fails closed rather than being marked applied.
func verifyInstalled(db *gorm.DB, script string) error {
	for _, statement := range splitStatements(script) {
		if strings.EqualFold(statement, "SET NAMES utf8mb4") {
			continue
		}
		if match := createTable.FindStringSubmatch(statement); match != nil {
			if err := verifyTableParts(db, match[1], match[2], false); err != nil {
				return err
			}
			continue
		}
		if match := alterTable.FindStringSubmatch(statement); match != nil {
			if err := verifyTableParts(db, match[1], match[2], true); err != nil {
				return err
			}
			continue
		}
		return fmt.Errorf("unsupported SQL for structural verification")
	}
	return nil
}

func verifyTableParts(db *gorm.DB, table, definitions string, alter bool) error {
	metadata := db.Migrator()
	if !metadata.HasTable(table) {
		return fmt.Errorf("required table %s is missing", table)
	}
	for _, part := range splitDefinitions(definitions) {
		if alter {
			var ok bool
			part, ok = strings.CutPrefix(part, "ADD ")
			if !ok {
				return fmt.Errorf("unsupported alteration to %s", table)
			}
			part = strings.TrimPrefix(part, "COLUMN ")
		}
		fields := strings.Fields(part)
		if len(fields) < 2 {
			return fmt.Errorf("unsupported definition for %s", table)
		}
		var name string
		var exists bool
		switch fields[0] {
		case "CONSTRAINT":
			name = fields[1]
			exists = metadata.HasConstraint(table, name)
		case "KEY", "UNIQUE", "PRIMARY":
			switch fields[0] {
			case "PRIMARY":
				name = "PRIMARY"
			case "UNIQUE":
				if len(fields) < 3 || fields[1] != "KEY" {
					return fmt.Errorf("unsupported unique index for %s", table)
				}
				name = fields[2]
			default:
				name = fields[1]
			}
			if name == "PRIMARY" && db.Name() == "sqlite" {
				return fmt.Errorf("unsupported primary key verification for SQLite")
			}
			exists = metadata.HasIndex(table, name)
		default:
			name = fields[0]
			if !identifier.MatchString(name) {
				return fmt.Errorf("unsupported column definition for %s", table)
			}
			exists = metadata.HasColumn(table, name)
		}
		if !exists {
			return fmt.Errorf("required schema object %s.%s is missing", table, name)
		}
	}
	return nil
}

// splitDefinitions handles composite indexes, nested CHECK expressions and
// quoted strings without treating their commas as definition boundaries.
func splitDefinitions(sql string) []string {
	var parts []string
	var quote byte
	var depth, start int
	for i := 0; i < len(sql); i++ {
		ch := sql[i]
		if quote != 0 {
			switch ch {
			case '\\':
				i++
			case quote:
				if i+1 < len(sql) && sql[i+1] == quote {
					i++
				} else {
					quote = 0
				}
			}
			continue
		}
		switch ch {
		case '\'', '"', '`':
			quote = ch
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(sql[start:i]))
				start = i + 1
			}
		}
	}
	return append(parts, strings.TrimSpace(sql[start:]))
}
