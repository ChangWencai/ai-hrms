#!/usr/bin/env node
// Cross-checks the REST implementation surface against the OpenAPI contract.
// Both sides are normalised so that go-zero notation (":id") and OpenAPI
// notation ("{id}") compare equal regardless of parameter names.
import { readFileSync } from 'node:fs'

const strict = process.argv.includes('--strict')
const app = readFileSync('internal/app/app.go', 'utf8')
const contract = readFileSync('contracts/openapi.yaml', 'utf8')

const methodNames = { Get: 'get', Post: 'post', Put: 'put', Patch: 'patch', Delete: 'delete' }
const duplicates = []
function addOperation(routes, key, source) {
  if (routes.has(key)) duplicates.push(`${source}: ${key}`)
  routes.add(key)
}

function normalise(path) {
  return path
    .replace(/\{[A-Za-z0-9_]+\}/g, '{p}')
    .replace(/:([A-Za-z][A-Za-z0-9_]*)/g, '{p}')
}

const implemented = new Set()
for (const match of app.matchAll(/http\.Method(Get|Post|Put|Patch|Delete),\s*"([^"]+)"/g)) {
  const method = methodNames[match[1]]
  const path = normalise(match[2])
  if (!path.startsWith('/v1/')) continue
  addOperation(implemented, method + ' ' + path, 'implemented')
}

const documented = new Set()
let currentPath = null
for (const line of contract.split('\n')) {
  const pathMatch = /^  (\/v1\S*?):$/.exec(line)
  if (pathMatch) {
    currentPath = normalise(pathMatch[1])
    continue
  }
  const methodMatch = /^    (get|post|put|patch|delete):$/.exec(line)
  if (methodMatch && currentPath) addOperation(documented, methodMatch[1] + ' ' + currentPath, 'documented')
}

const missingInContract = [...implemented].filter((entry) => !documented.has(entry)).sort()
const missingInCode = [...documented].filter((entry) => !implemented.has(entry)).sort()

console.log(`implemented operations: ${implemented.size}`)
console.log(`documented operations: ${documented.size}`)

if (duplicates.length > 0) {
  console.error('\nequivalent operations declared more than once:')
  for (const entry of duplicates.sort()) console.error('  ' + entry)
}
if (missingInContract.length > 0) {
  console.log('\nimplemented but not documented:')
  for (const entry of missingInContract) console.log('  ' + entry)
}
if (missingInCode.length > 0) {
  console.log('\ndocumented but not implemented:')
  for (const entry of missingInCode) console.log('  ' + entry)
}

if (missingInContract.length === 0 && missingInCode.length === 0 && duplicates.length === 0) {
  console.log('\nREST surface matches the contract')
  process.exit(0)
}
if (strict) process.exit(1)
console.log('\nadvisory mode: run with --strict to fail on drift')
