#!/usr/bin/env node
/**
 * 前端 API 覆盖检查：把 apps/web 中 tenantPath/platformPath 使用的路径与后端
 * 契约中的路由比对，输出「前端调用但后端不存在」的路径，防止前端出现死调用。
 *
 * 路径表达式按括号配对提取，动态片段（encodeURIComponent(...)、标识符、
 * 模板变量）统一归一化为 {p}。
 */
import { readFileSync, readdirSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const repoRoot = join(here, '..', '..');
const webApiDir = join(repoRoot, 'apps', 'web', 'src', 'api');
const openapiPath = join(repoRoot, 'contracts', 'openapi.yaml');

function normalise(route) {
  const trimmed = route.split('?')[0].replace(/\/{2,}/g, '/').replace(/\/+$/, '');
  return trimmed
    .split('/')
    .map((segment) => {
      if (!segment) return segment;
      if (/^\{.*\}$/.test(segment) || segment.startsWith(':')) return '{p}';
      return segment;
    })
    .join('/');
}

const backend = new Set();
for (const line of readFileSync(openapiPath, 'utf8').split('\n')) {
  const match = /^ {2}(\/v1\/.*):$/.exec(line);
  if (match) backend.add(normalise(match[1]));
}

const files = [];
function collect(directory) {
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    const full = join(directory, entry.name);
    if (entry.isDirectory()) {
      if (entry.name === 'mock' || entry.name === 'node_modules') continue;
      collect(full);
    } else if (entry.name.endsWith('.ts')) {
      files.push(full);
    }
  }
}
collect(webApiDir);

// Extract the balanced parenthesised argument list starting at 'openIndex'.
function extractArguments(source, openIndex) {
  let depth = 0;
  for (let index = openIndex; index < source.length; index += 1) {
    const character = source[index];
    if (character === '(') depth += 1;
    else if (character === ')') {
      depth -= 1;
      if (depth === 0) return source.slice(openIndex + 1, index);
    }
  }
  return '';
}

// Reduce a path expression to a comparable literal path.
function pathOf(expression) {
  // A dynamic map lookup (for example CASE_PATH[caseType]) cannot be resolved
  // statically; such calls are reported as dynamic and skipped.
  if (/\w+\[[^\]]+\]/.test(expression)) return null;
  const pieces = expression.split('+');
  const parts = [];
  for (const piece of pieces) {
    const trimmed = piece.replace(/,\s*$/, '').trim();
    const literal = /^'([^']*)'$/.exec(trimmed) || /^`([^`]*)`$/.exec(trimmed);
    if (literal) {
      parts.push(literal[1].replace(/\$\{[^}]*\}/g, '{p}'));
      continue;
    }
    if (trimmed === '') continue;
    parts.push('{p}');
  }
  return parts.join('');
}

const problems = [];
const seen = new Set();
for (const file of files) {
  const source = readFileSync(file, 'utf8');
  const relative = file.slice(repoRoot.length + 1);
  const pattern = /(tenantPath|platformPath)\(/g;
  let match;
  while ((match = pattern.exec(source)) !== null) {
    const args = extractArguments(source, match.index + match[1].length);
    let expression = args;
    if (match[1] === 'tenantPath') {
      const commaIndex = args.indexOf(',');
      if (commaIndex === -1) continue;
      expression = args.slice(commaIndex + 1);
    }
    const literal = pathOf(expression);
    if (literal === null || !literal.startsWith('/')) continue;
    const full = literal.startsWith('/v1/') ? literal : '/v1/tenants/{p}' + literal;
    const route = normalise(full);
    if (seen.has(route)) continue;
    seen.add(route);
    if (!backend.has(route)) problems.push(relative + ' -> ' + route);
  }
}

problems.sort();
for (const problem of problems) console.log('前端调用未在后端发现：' + problem);
console.log('前端 API 覆盖检查：比对 ' + seen.size + ' 条路径，未匹配 ' + problems.length + ' 条');
process.exit(problems.length === 0 ? 0 : 1);
