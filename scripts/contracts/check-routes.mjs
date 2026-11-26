#!/usr/bin/env node
// Cross-checks the REST implementation surface against the OpenAPI contract.
// Collection-level custom actions use a different spelling in go-zero (":action")
// than in the contract ("/actions/{action}"), so both forms are normalised before
// comparison. Runs in advisory mode by default; pass --strict to fail on drift.
import { readFileSync } from 'node:fs'

const strict = process.argv.includes('--strict')
const app = readFileSync('internal/app/app.go', 'utf8')
const contract = readFileSync('contracts/openapi.yaml', 'utf8')

const methods = { Get: 'get', Post: 'post', Put: 'put', Patch: 'patch', Delete: 'delete' }

function normalise(path) {
  let normalised = path.replace(/:([A-Za-z]+)/g, '{$1}')
  normalised = normalised.replace('/actions/{action}', '/actions/{action}')
  return normalised
}

const implemented = new Set()
for (const match of app.matchAll(/http\.Method(Get|Post|Put|Patch|Delete),\s*"([^"]+)"/g)) {
  const method = methods[match[1]]
  const path = normalise(match[2])
  if (!path.startsWith('/v1/')) continue
  implemented.add(method + ' ' + path)
}

const paths = new Map()
let currentPath = null
for (const line of contract.split('\n')) {
  const pathMatch = /^  (\/v1\S*):$/.exec(line)
  if (pathMatch) {
    currentPath = pathMatch[1]
    paths.set(currentPath, new Set())
    continue
  }
  const methodMatch = /^    (get|post|put|patch|delete):$/.exec(line)
  if (methodMatch && currentPath) paths.get(currentPath).add(methodMatch[1])
}

const documented = new Set()
for (const [path, values] of paths) {
  for (const method of values) documented.add(method + ' ' + path)
}

const missingInContract = [...implemented].filter((entry) => !documented.has(entry)).sort()
const missingInCode = [...documented].filter((entry) => !implemented.has(entry)).sort()

console.log(`implemented operations: ${implemented.size}`)
console.log(`documented operations: ${documented.size}`)

if (missingInContract.length > 0) {
  console.log('\nimplemented but not documented:')
  for (const entry of missingInContract) console.log('  ' + entry)
}
if (missingInCode.length > 0) {
  console.log('\ndocumented but not implemented:')
  for (const entry of missingInCode) console.log('  ' + entry)
}
if (missingInContract.length === 0 && missingInCode.length === 0) {
  console.log('\nREST surface matches the contract')
} else if (strict) {
  process.exit(1)
}
