#!/usr/bin/env node
/**
 * 权限守卫检查：确认每个 REST 处理器都执行了权限校验。
 *
 * 部分处理器刻意不校验：
 *  - iam 的登录/注册/刷新等前置认证端点，以及本人会话端点
 *  - 平台运营端点由 guard.AuthorizePlatform 中间件校验运营者身份
 *  - 知识库文件内容上传由上传令牌校验
 * 白名单在 scripts/contracts/unguarded-allowlist.json 中维护，新增处理器若未
 * 校验权限且不在白名单中，检查失败。
 */
import { readFileSync, readdirSync, existsSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const repoRoot = join(here, '..', '..');
const allowlistPath = join(here, 'unguarded-allowlist.json');

const allowlist = existsSync(allowlistPath)
  ? JSON.parse(readFileSync(allowlistPath, 'utf8'))
  : {};

const handlerFiles = [];
function collect(directory) {
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    const full = join(directory, entry.name);
    if (entry.isDirectory()) {
      if (entry.name === 'node_modules' || entry.name === 'testdata') continue;
      collect(full);
    } else if (entry.name === 'http.go') {
      handlerFiles.push(full);
    }
  }
}
collect(join(repoRoot, 'internal'));

const problems = [];
let guarded = 0;
let allowed = 0;
for (const file of handlerFiles) {
  const relative = file.slice(repoRoot.length + 1);
  const source = readFileSync(file, 'utf8');
  const pattern = /^func \(h \*Handlers\) (\w+)\(w http\.ResponseWriter, r \*http\.Request\)/gm;
  let match;
  while ((match = pattern.exec(source)) !== null) {
    const name = match[1];
    if (name === 'require') continue;
    const nextFunc = source.indexOf('\nfunc ', match.index + 1);
    const body = source.slice(match.index, nextFunc === -1 ? source.length : nextFunc);
    const key = relative + ':' + name;
    if (/h\.require\(|h\.authorize\(/.test(body)) {
      guarded++;
      continue;
    }
    if (allowlist[key]) {
      allowed++;
      continue;
    }
    problems.push(key);
  }
}

for (const problem of problems) {
  console.log('未校验权限且不在白名单：' + problem);
}
console.log(
  '权限守卫检查：已校验 ' + guarded + ' 个处理器，白名单 ' + allowed +
  ' 个，未校验 ' + problems.length + ' 个'
);
process.exit(problems.length === 0 ? 0 : 1);
