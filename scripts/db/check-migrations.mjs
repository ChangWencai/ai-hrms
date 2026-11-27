#!/usr/bin/env node
// Static checks for the SQL baseline and ordered migrations. This catches the
// mistakes that would otherwise only surface against a real MySQL server:
// migrations that target unknown tables, duplicate column additions, unordered
// migration ids and missing statement terminators.
import { readFileSync, readdirSync } from 'node:fs'
import { join } from 'node:path'

const schemaPath = 'docs/ai-native-hr/DATABASE_SCHEMA.sql'
const migrationDir = 'migrations'

const schema = readFileSync(schemaPath, 'utf8')
const failures = []

const tables = new Map()
for (const match of schema.matchAll(/CREATE TABLE (\w+) \(([\s\S]*?)\n\) ENGINE/g)) {
  const columns = new Set()
  for (const line of match[2].split('\n')) {
    const column = /^\s{4}([a-z_0-9]+)\s/.exec(line)
    if (column) columns.add(column[1])
  }
  tables.set(match[1], columns)
}

const migrations = readdirSync(migrationDir)
  .filter((name) => name.endsWith('.sql'))
  .sort()

const seenIds = new Set()
let addedColumns = 0
for (const name of migrations) {
  const id = name.split('_')[0]
  if (!/^\d{4}$/.test(id)) failures.push(`${name}: migration id must be four digits`)
  if (seenIds.has(id)) failures.push(`${name}: duplicate migration id ${id}`)
  seenIds.add(id)

  const sql = readFileSync(join(migrationDir, name), 'utf8')
  if (!sql.trim().endsWith(';')) failures.push(`${name}: file must end with a semicolon`)
  for (const match of sql.matchAll(/ALTER TABLE (\w+)\s+([\s\S]*?);/g)) {
    const table = match[1]
    const columns = tables.get(table)
    if (!columns) {
      failures.push(`${name}: unknown table ${table}`)
      continue
    }
    for (const columnMatch of match[2].matchAll(/ADD COLUMN\s+([a-z_0-9]+)/gi)) {
      const column = columnMatch[1]
      if (columns.has(column)) failures.push(`${name}: ${table}.${column} already exists in the baseline`)
      columns.add(column)
      addedColumns++
    }
  }
}

// Every migration must be mounted into the mysql container, otherwise a fresh
// install silently misses it and only the tables created directly by hand on an
// existing database work.
const compose = readFileSync('compose.yaml', 'utf8')
for (const name of migrations) {
  if (!compose.includes('migrations/' + name)) {
    failures.push(`${name}: not mounted in compose.yaml`)
  }
}

const ordered = migrations.map((name) => name.split('_')[0]).join(',')
const sorted = [...migrations.map((name) => name.split('_')[0])].sort().join(',')
if (ordered !== sorted) failures.push('migrations are not applied in ascending id order')

console.log(`baseline tables: ${tables.size}`)
console.log(`migrations: ${migrations.length} (${migrations.join(', ')})`)
console.log(`columns added by migrations: ${addedColumns}`)

if (failures.length > 0) {
  console.error('\nmigration check failed:')
  for (const failure of failures) console.error(`  - ${failure}`)
  process.exit(1)
}
console.log('\nvalidation passed')
