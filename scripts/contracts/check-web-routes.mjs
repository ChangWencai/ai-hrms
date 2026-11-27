#!/usr/bin/env node
// 校验前端路由/导航/视图三者一致：
//   1. 每个视图组件都被 router 引用（否则是写了却进不去的页面）
//   2. 每个导航项都指向真实存在的路由（否则点菜单 404）
// 这两类问题都不报错、不崩溃，只是页面永远打不开，只能静态比对发现。
import fs from 'node:fs'
import path from 'node:path'

const ROOT = path.resolve(path.dirname(new URL(import.meta.url).pathname), '../..')
const WEB_SRC = path.join(ROOT, 'apps/web/src')
const ROUTER = path.join(WEB_SRC, 'router/routes.ts')
const NAV = path.join(WEB_SRC, 'router/nav.ts')

function walk(dir, files = []) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) walk(full, files)
    else if (entry.isFile() && entry.name.endsWith('.vue')) files.push(full)
  }
  return files
}

const routerSource = fs.readFileSync(ROUTER, 'utf8')
const problems = []

// 1) 视图必须被路由引用
const routedViews = new Set()
for (const match of routerSource.matchAll(/import\('@\/views\/([^']+)'\)/g)) {
  routedViews.add(match[1].split('/').pop())
}
const views = walk(path.join(WEB_SRC, 'views'))
for (const view of views) {
  const name = path.basename(view)
  if (!routedViews.has(name)) {
    problems.push('视图未被任何路由引用：' + path.relative(ROOT, view))
  }
}

// 2) 导航目标必须有对应路由
const routePaths = new Set()
for (const match of routerSource.matchAll(/path: '([^']+)'/g)) routePaths.add(match[1].replace(/^\/+|\/+$/g, ''))
const navSource = fs.readFileSync(NAV, 'utf8')
let navCount = 0
for (const match of navSource.matchAll(/to:\s*base\s*\+\s*'([^']+)'/g)) {
  navCount += 1
  const target = match[1].replace(/^\/+|\/+$/g, '')
  if (target && !routePaths.has(target)) {
    problems.push('导航项指向不存在的路由：' + match[1] + '（期望路由 path: ' + target + '）')
  }
}

console.log('前端路由一致性：视图 ' + views.length + ' 个、路由 ' + routePaths.size + ' 条、导航 ' + navCount + ' 项')
if (problems.length > 0) {
  console.error('发现不一致：')
  for (const problem of problems) console.error('  - ' + problem)
  process.exit(1)
}
console.log('前端路由一致性检查通过')
