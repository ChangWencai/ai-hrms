#!/usr/bin/env node
/**
 * AI Native HR 契约校验（零第三方依赖、无网络）。
 *
 * 用法：
 *   node scripts/contracts/check.mjs                 校验全部契约源
 *   node scripts/contracts/check.mjs --write-openapi-json
 *                                                    由 openapi.yaml 重新生成 openapi.json 后校验
 *   node scripts/contracts/check.mjs --quiet         仅输出失败与摘要
 *
 * 校验内容：
 *   1. OpenAPI YAML 可解析、3.1.0 结构、servers/security、路由与 operationId 唯一、
 *      本地 $ref 可解析、通用错误响应覆盖、Idempotency-Key / If-Match / X-Request-ID / traceparent，
 *      并与 scripts/contracts/contract-manifest.json（由 API_DESIGN 提取的基线）逐条比对，
 *      与 openapi.json 生成物一致性比对。
 *   2. JSON Schema draft 2020-12 结构合法、所有 $ref 可解析、事件 type 出现在 Schema 或事件目录映射中。
 *   3. proto3 文件括号/package/go_package/字段号与服务方法检查，并与文档基线字段号比对。
 *   4. 基线清单计数与实际契约条目一致。
 */
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { isDeepStrictEqual } from 'node:util';

const HERE = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(HERE, '..', '..');
const ARGS = new Set(process.argv.slice(2));
const WRITE_JSON = ARGS.has('--write-openapi-json');
const QUIET = ARGS.has('--quiet');

const OPENAPI_YAML = path.join(ROOT, 'contracts/openapi.yaml');
const OPENAPI_JSON = path.join(ROOT, 'contracts/openapi.json');
const MVP_SCHEMA = path.join(ROOT, 'contracts/jsonschema/mvp.v1.schema.json');
const EVENTS_DIR = path.join(ROOT, 'contracts/events');
const PROTO_DIR = path.join(ROOT, 'contracts/proto/hr/v1');
const MANIFEST_FILE = path.join(HERE, 'contract-manifest.json');

const failures = [];
const warnings = [];
let checks = 0;
// 早期失败（如 YAML 无法解析）也要能输出摘要，因此共享状态先声明
const operations = [];
let eventFiles = [];
let protoTexts = new Map();
let mvp = null;

function fail(message) { failures.push(message); }
function warn(message) { warnings.push(message); }
function expect(condition, message) { checks++; if (!condition) fail(message); return condition; }
function section(title) { if (!QUIET) console.log('\n== ' + title + ' =='); }
function info(message) { if (!QUIET) console.log('  ' + message); }

// ===========================================================================
// 1. 极简 YAML 解析器（覆盖本仓库 YAML 子集：块映射/块序列/引号标量/行内标量数组）
// ===========================================================================
class YamlError extends Error {}

function stripYamlComment(line) {
  let inSingle = false;
  let inDouble = false;
  let out = '';
  for (let i = 0; i < line.length; i++) {
    const ch = line[i];
    if (inDouble) {
      out += ch;
      if (ch === '\\') { out += line[i + 1] || ''; i++; continue; }
      if (ch === '"') inDouble = false;
      continue;
    }
    if (inSingle) {
      out += ch;
      if (ch === "'") {
        if (line[i + 1] === "'") { out += "'"; i++; } else inSingle = false;
      }
      continue;
    }
    if (ch === '"') { inDouble = true; out += ch; continue; }
    if (ch === "'") { inSingle = true; out += ch; continue; }
    if (ch === '#' && (i === 0 || line[i - 1] === ' ' || line[i - 1] === '\t')) break;
    out += ch;
  }
  return out;
}

function tokenizeYaml(text) {
  const raw = text.split('\n');
  const toks = [];
  for (let i = 0; i < raw.length; i++) {
    let line = raw[i];
    if (i === 0) line = line.replace(/^\uFEFF/, '');
    const trimmed = line.trim();
    if (trimmed === '' || trimmed.startsWith('#') || trimmed === '---' || trimmed === '...') continue;
    const cleaned = stripYamlComment(line).replace(/\s+$/, '');
    if (cleaned.trim() === '') continue;
    const m = cleaned.match(/^( *)(.*)$/);
    if (cleaned.slice(0, m[1].length).includes('\t') || /^\t/.test(cleaned)) {
      throw new YamlError('第 ' + (i + 1) + ' 行：缩进不能使用制表符');
    }
    toks.push({ line: i + 1, indent: m[1].length, content: m[2] });
  }
  return toks;
}

const YAML_NUM = /^[-+]?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][-+]?[0-9]+)?$/;

function yamlScalar(text, tok) {
  const s = text.trim();
  if (s === '') return null;
  if (s.startsWith('"')) {
    if (!s.endsWith('"') || s.length < 2) throw new YamlError('第 ' + tok.line + ' 行：双引号字符串未闭合');
    try { return JSON.parse(s); } catch (err) { throw new YamlError('第 ' + tok.line + ' 行：双引号字符串转义非法 (' + err.message + ')'); }
  }
  if (s.startsWith("'")) {
    if (!s.endsWith("'") || s.length < 2) throw new YamlError('第 ' + tok.line + ' 行：单引号字符串未闭合');
    return s.slice(1, -1).replace(/''/g, "'");
  }
  if (s === '[]') return [];
  if (s === '{}') return {};
  if (s.startsWith('[')) return parseFlowSeq(s, tok);
  if (s.startsWith('{')) throw new YamlError('第 ' + tok.line + ' 行：不支持非空行内映射');
  if (/^(~|null)$/i.test(s)) return null;
  if (s === 'true') return true;
  if (s === 'false') return false;
  if (YAML_NUM.test(s)) return Number(s);
  return s;
}

function parseFlowSeq(text, tok) {
  if (!text.endsWith(']')) throw new YamlError('第 ' + tok.line + ' 行：行内数组未闭合');
  const inner = text.slice(1, -1);
  const parts = [];
  let cur = '';
  let inDouble = false;
  let inSingle = false;
  for (let i = 0; i < inner.length; i++) {
    const ch = inner[i];
    if (inDouble) {
      cur += ch;
      if (ch === '\\') { cur += inner[i + 1] || ''; i++; continue; }
      if (ch === '"') inDouble = false;
      continue;
    }
    if (inSingle) {
      cur += ch;
      if (ch === "'") { if (inner[i + 1] === "'") { cur += "'"; i++; } else inSingle = false; }
      continue;
    }
    if (ch === '"') { inDouble = true; cur += ch; continue; }
    if (ch === "'") { inSingle = true; cur += ch; continue; }
    if (ch === ',') { parts.push(cur); cur = ''; continue; }
    cur += ch;
  }
  if (cur.trim() !== '' || parts.length) parts.push(cur);
  return parts.filter((p) => p.trim() !== '').map((p) => yamlScalar(p, tok));
}

function yamlSplitKey(tok) {
  const content = tok.content;
  if (content.startsWith('"') || content.startsWith("'")) {
    const quote = content[0];
    let end = -1;
    for (let i = 1; i < content.length; i++) {
      if (quote === '"') {
        if (content[i] === '\\') { i++; continue; }
        if (content[i] === '"') { end = i; break; }
      } else {
        if (content[i] === "'") {
          if (content[i + 1] === "'") { i++; continue; }
          end = i; break;
        }
      }
    }
    if (end < 0) throw new YamlError('第 ' + tok.line + ' 行：键的引号未闭合');
    const key = quote === '"' ? JSON.parse(content.slice(0, end + 1)) : content.slice(1, end).replace(/''/g, "'");
    const rest = content.slice(end + 1);
    if (!rest.startsWith(':')) throw new YamlError('第 ' + tok.line + ' 行：键后缺少冒号');
    return { key, value: rest.slice(1).trim() };
  }
  for (let i = 0; i < content.length; i++) {
    if (content[i] === ':' && (i === content.length - 1 || content[i + 1] === ' ')) {
      return { key: content.slice(0, i).trim(), value: content.slice(i + 1).trim() };
    }
  }
  throw new YamlError('第 ' + tok.line + ' 行：无法识别的映射行：' + content.slice(0, 80));
}

function yamlLooksLikeKey(text) {
  for (let i = 0; i < text.length; i++) {
    if (text[i] === ':' && (i === text.length - 1 || text[i + 1] === ' ')) {
      return i > 0 && !/[\[\]{},]/.test(text.slice(0, i));
    }
  }
  return false;
}

function parseYaml(text) {
  const toks = tokenizeYaml(text);
  let pos = 0;
  const peek = () => toks[pos];
  const throwAt = (tok, msg) => { throw new YamlError('第 ' + (tok ? tok.line : 'EOF') + ' 行：' + msg); };

  function parseBlock(indent) {
    const tok = peek();
    if (!tok || tok.indent < indent) return null;
    if (tok.indent > indent) throwAt(tok, '缩进不一致');
    if (tok.content === '-' || tok.content.startsWith('- ')) return parseSeq(indent);
    return parseMap(indent);
  }

  function parseMapEntries(out, indent) {
    while (true) {
      const tok = peek();
      if (!tok || tok.indent < indent) break;
      if (tok.indent > indent) throwAt(tok, '意外的缩进');
      if (tok.content === '-' || tok.content.startsWith('- ')) break;
      const kv = yamlSplitKey(tok);
      if (Object.prototype.hasOwnProperty.call(out, kv.key)) throwAt(tok, '重复键：' + kv.key);
      pos++;
      if (kv.value === '') {
        const next = peek();
        if (next && next.indent > indent) out[kv.key] = parseBlock(next.indent);
        else out[kv.key] = null;
      } else {
        out[kv.key] = yamlScalar(kv.value, tok);
      }
    }
    return out;
  }

  function parseMap(indent) {
    return parseMapEntries({}, indent);
  }

  // 块序列条目内的紧凑映射：- key: value \n   其它键: 值
  function parseCompactMap(rest, tok, indent) {
    const out = {};
    const kv = yamlSplitKey({ line: tok.line, content: rest });
    if (kv.value === '') {
      const next = peek();
      if (next && next.indent > indent + 2) out[kv.key] = parseBlock(next.indent);
      else out[kv.key] = null;
    } else {
      out[kv.key] = yamlScalar(kv.value, tok);
    }
    const next = peek();
    if (next && next.indent === indent + 2 && !(next.content === '-' || next.content.startsWith('- '))) {
      parseMapEntries(out, indent + 2);
    }
    return out;
  }

  function parseSeq(indent) {
    const out = [];
    while (true) {
      const tok = peek();
      if (!tok || tok.indent < indent) break;
      if (tok.indent > indent) throwAt(tok, '意外的缩进');
      if (!(tok.content === '-' || tok.content.startsWith('- '))) break;
      if (tok.content === '-') {
        pos++;
        const next = peek();
        if (!next || next.indent <= indent) out.push(null);
        else out.push(parseBlock(next.indent));
      } else {
        const rest = tok.content.slice(2).trim();
        if (rest === '') { pos++; out.push(null); continue; }
        if (rest.startsWith('- ')) throwAt(tok, '不支持嵌套行内序列');
        pos++;
        if (!rest.startsWith('"') && !rest.startsWith("'") && !rest.startsWith('[') && yamlLooksLikeKey(rest)) {
          out.push(parseCompactMap(rest, tok, indent));
        } else {
          out.push(yamlScalar(rest, tok));
        }
      }
    }
    return out;
  }

  if (toks.length === 0) return null;
  const value = parseBlock(0);
  if (pos !== toks.length) throwAt(peek(), '文档结尾仍有未解析内容');
  return value;
}

// ===========================================================================
// 2. JSON Schema（draft 2020-12）结构校验
// ===========================================================================
const SCHEMA_TYPES = new Set(['null', 'boolean', 'object', 'array', 'number', 'string', 'integer']);
const STRING_KEYWORDS = new Set(['$id', '$schema', '$anchor', '$dynamicAnchor', '$comment', 'title', 'description', 'format', 'pattern', 'contentEncoding', 'contentMediaType', 'contentSchema']);
const NUMBER_KEYWORDS = new Set(['minimum', 'maximum', 'exclusiveMinimum', 'exclusiveMaximum', 'multipleOf', 'minLength', 'maxLength', 'minItems', 'maxItems', 'minProperties', 'maxProperties', 'minContains', 'maxContains']);
const ARRAY_SCHEMA_KEYWORDS = new Set(['allOf', 'anyOf', 'oneOf', 'prefixItems']);
const BOOL_KEYWORDS = new Set(['deprecated', 'readOnly', 'writeOnly', 'uniqueItems', 'additionalItems']);
const SINGLE_SCHEMA_KEYWORDS = new Set(['items', 'contains', 'propertyNames', 'if', 'then', 'else', 'not', 'unevaluatedItems', 'unevaluatedProperties']);
const MAP_SCHEMA_KEYWORDS = new Set(['properties', 'patternProperties', '$defs', 'dependentSchemas']);
const IGNORED_KEYWORDS = new Set(['$ref', '$dynamicRef', 'required', 'enum', 'const', 'default', 'examples', 'example', 'additionalProperties', 'dependencies', 'dependentRequired', 'minContains', 'maxContains']);

function validateSchemaNode(node, where, errors, opts = {}) {
  const at = (suffix) => where + suffix;
  if (typeof node === 'boolean') return;
  if (node === null || typeof node !== 'object' || Array.isArray(node)) {
    errors.push(at(' 必须为对象或布尔值'));
    return;
  }
  if (typeof node.$ref === 'string') {
    if (!/^[#\w]/.test(node.$ref)) errors.push(at(' $ref 格式非法'));
  } else if (node.$ref !== undefined) {
    errors.push(at(' $ref 必须为字符串'));
  }
  if (node.nullable !== undefined) errors.push(at(' 使用了 JSON Schema 2020-12 已移除的 nullable 关键字；应使用 type: [..., "null"]'));
  if (node.type !== undefined) {
    const types = Array.isArray(node.type) ? node.type : [node.type];
    if (types.length === 0) errors.push(at(' type 不能为空'));
    const seen = new Set();
    for (const t of types) {
      if (typeof t !== 'string' || !SCHEMA_TYPES.has(t)) errors.push(at(' 非法 type：' + String(t)));
      if (seen.has(t)) errors.push(at(' type 重复：' + t));
      seen.add(t);
    }
  }
  if (node.required !== undefined) {
    if (!Array.isArray(node.required) || node.required.some((r) => typeof r !== 'string')) errors.push(at(' required 必须为字符串数组'));
    else if (new Set(node.required).size !== node.required.length) errors.push(at(' required 存在重复项'));
  }
  if (node.enum !== undefined) {
    if (!Array.isArray(node.enum) || node.enum.length === 0) errors.push(at(' enum 必须为非空数组'));
    else {
      const keys = node.enum.map((v) => JSON.stringify(v));
      if (new Set(keys).size !== keys.length) errors.push(at(' enum 存在重复值'));
    }
  }
  for (const kw of STRING_KEYWORDS) {
    if (node[kw] !== undefined && typeof node[kw] !== 'string') errors.push(at(' ' + kw + ' 必须为字符串'));
  }
  for (const kw of NUMBER_KEYWORDS) {
    if (node[kw] !== undefined && typeof node[kw] !== 'number') errors.push(at(' ' + kw + ' 必须为数字'));
  }
  for (const kw of BOOL_KEYWORDS) {
    if (node[kw] !== undefined && typeof node[kw] !== 'boolean') errors.push(at(' ' + kw + ' 必须为布尔值'));
  }
  for (const kw of ARRAY_SCHEMA_KEYWORDS) {
    if (node[kw] === undefined) continue;
    if (!Array.isArray(node[kw]) || node[kw].length === 0) { errors.push(at(' ' + kw + ' 必须为非空数组')); continue; }
    node[kw].forEach((child, i) => validateSchemaNode(child, at('.' + kw + '[' + i + ']'), errors, opts));
  }
  for (const kw of SINGLE_SCHEMA_KEYWORDS) {
    if (node[kw] === undefined) continue;
    if (kw === 'items' && Array.isArray(node[kw])) { errors.push(at(' items 不能为数组（2020-12 请使用 prefixItems）')); continue; }
    validateSchemaNode(node[kw], at('.' + kw), errors, opts);
  }
  if (node.additionalProperties !== undefined && typeof node.additionalProperties !== 'boolean') {
    validateSchemaNode(node.additionalProperties, at('.additionalProperties'), errors, opts);
  }
  for (const kw of MAP_SCHEMA_KEYWORDS) {
    if (node[kw] === undefined) continue;
    if (node[kw] === null || typeof node[kw] !== 'object' || Array.isArray(node[kw])) { errors.push(at(' ' + kw + ' 必须为对象')); continue; }
    for (const [key, child] of Object.entries(node[kw])) {
      validateSchemaNode(child, at('.' + kw + '["' + key + '"]'), errors, opts);
    }
  }
  for (const key of Object.keys(node)) {
    if (key.startsWith('x-') || key.startsWith('$') || key.startsWith('@')) continue;
    if (IGNORED_KEYWORDS.has(key)) continue;
    if (STRING_KEYWORDS.has(key) || NUMBER_KEYWORDS.has(key) || BOOL_KEYWORDS.has(key)) continue;
    if (ARRAY_SCHEMA_KEYWORDS.has(key) || SINGLE_SCHEMA_KEYWORDS.has(key) || MAP_SCHEMA_KEYWORDS.has(key)) continue;
    if (key === 'type' || key === 'required' || key === 'enum' || key === 'const' || key === 'default' || key === 'examples' || key === 'example') continue;
    if (key === 'additionalProperties' || key === 'items') continue;
    errors.push(at(' 未知 JSON Schema 关键字：' + key));
  }
}

// 指针与 $ref 解析
function jsonPointer(doc, pointer) {
  if (pointer === '' || pointer === '/') return doc;
  let cur = doc;
  for (const rawPart of pointer.split('/').slice(1)) {
    const part = decodeURIComponent(rawPart).replace(/~1/g, '/').replace(/~0/g, '~');
    if (cur === null || typeof cur !== 'object' || !(part in cur)) return undefined;
    cur = cur[part];
  }
  return cur;
}

function walkRefs(node, visit, pointer = '') {
  if (Array.isArray(node)) {
    node.forEach((child, i) => walkRefs(child, visit, pointer + '/' + i));
    return;
  }
  if (!node || typeof node !== 'object') return;
  for (const [key, value] of Object.entries(node)) {
    if (key === '$ref' && typeof value === 'string') visit(value, pointer);
    walkRefs(value, visit, pointer + '/' + key);
  }
}

// ===========================================================================
// 3. 读取并校验 OpenAPI
// ===========================================================================
section('OpenAPI（contracts/openapi.yaml）');

if (!fs.existsSync(OPENAPI_YAML)) {
  fail('缺少 contracts/openapi.yaml');
  finish();
}
const yamlText = fs.readFileSync(OPENAPI_YAML, 'utf8');
let openapi = null;
try {
  openapi = parseYaml(yamlText);
  info('YAML 解析通过（' + yamlText.split('\n').length + ' 行）');
  checks++;
} catch (err) {
  fail('OpenAPI YAML 解析失败：' + err.message);
  finish();
}

expect(openapi && openapi.openapi === '3.1.0', 'openapi 版本必须为 3.1.0，实际：' + (openapi && openapi.openapi));
expect(openapi.info && typeof openapi.info.title === 'string' && typeof openapi.info.version === 'string', 'info.title / info.version 缺失');
expect(Array.isArray(openapi.servers) && openapi.servers.some((s) => s.url === 'https://api.aihr.example'), 'servers 必须包含 https://api.aihr.example');
expect(Array.isArray(openapi.security) && openapi.security.some((req) => req.BearerAuth), '顶层 security 必须引用 BearerAuth');
expect(openapi.components && openapi.components.securitySchemes && openapi.components.securitySchemes.BearerAuth, '缺少 components.securitySchemes.BearerAuth');
const bearer = (openapi.components && openapi.components.securitySchemes && openapi.components.securitySchemes.BearerAuth) || {};
expect(bearer.type === 'http' && bearer.scheme === 'bearer', 'BearerAuth 必须为 http bearer');
expect(openapi.components && openapi.components.parameters && openapi.components.parameters.IdempotencyKey, '缺少 Idempotency-Key 参数定义');
expect(openapi.components && openapi.components.parameters && openapi.components.parameters.TenantId, '缺少 TenantId 路径参数定义');
expect(openapi.components && openapi.components.schemas && openapi.components.schemas.ProblemDetail, '缺少 ProblemDetail 通用错误 schema');
expect(openapi.components && openapi.components.schemas && openapi.components.schemas.PageInfo, '缺少 PageInfo 游标分页 schema');

// 本地 $ref 全部可解析
const refErrors = [];
let refCount = 0;
walkRefs(openapi, (ref, pointer) => {
  refCount++;
  if (!ref.startsWith('#/')) { refErrors.push(pointer + '：仅允许本地 $ref，发现 ' + ref); return; }
  if (jsonPointer(openapi, ref.slice(1)) === undefined) refErrors.push(pointer + '：无法解析 ' + ref);
});
expect(refErrors.length === 0, '存在无法解析的本地 $ref：\n    - ' + refErrors.join('\n    - '));
info('本地 $ref 解析：' + refCount + ' 处');

// 组件 schema 结构
const schemaErrors = [];
for (const [name, schema] of Object.entries((openapi.components && openapi.components.schemas) || {})) {
  validateSchemaNode(schema, 'components.schemas.' + name, schemaErrors);
}
expect(schemaErrors.length === 0, 'OpenAPI 组件 schema 结构问题：\n    - ' + schemaErrors.slice(0, 30).join('\n    - '));
info('组件 schema 结构合法：' + Object.keys(openapi.components.schemas).length + ' 个');

// 路由与 operation 检查
const METHODS = new Set(['get', 'post', 'put', 'patch', 'delete', 'options', 'head', 'trace']);
const tagNames = new Set((openapi.tags || []).map((t) => t.name));
const opIds = new Map();
const pathDup = new Map();
const opErrors = [];
for (const [p, item] of Object.entries(openapi.paths || {})) {
  if (!p.startsWith('/')) opErrors.push('路径必须以 / 开头：' + p);
  if (!p.startsWith('/v1/')) opErrors.push('路径必须以 /v1/ 开头：' + p);
  const routeShape = p.replace(/\{[^{}]+\}/g, '{}');
  if (pathDup.has(routeShape)) opErrors.push('等价路径重复：' + pathDup.get(routeShape) + ' 与 ' + p);
  pathDup.set(routeShape, p);
  if (!item || typeof item !== 'object') { opErrors.push('路径项不是对象：' + p); continue; }
  for (const key of Object.keys(item)) {
    if (key === 'parameters' || key === 'summary' || key === 'description' || key === '$ref' || key.startsWith('x-')) continue;
    if (!METHODS.has(key)) opErrors.push(p + ' 存在未知方法或字段：' + key);
  }
  const methods = Object.keys(item).filter((k) => METHODS.has(k));
  if (methods.length === 0) opErrors.push(p + ' 没有任何操作');
  for (const method of methods) {
    const op = item[method];
    const ctx = method.toUpperCase() + ' ' + p;
    if (!op || typeof op !== 'object') { opErrors.push(ctx + ' 操作不是对象'); continue; }
    const opId = op.operationId;
    if (typeof opId !== 'string' || !/^[a-z][A-Za-z0-9]*$/.test(opId)) opErrors.push(ctx + ' operationId 非法：' + String(opId));
    else if (opIds.has(opId)) opErrors.push(ctx + ' operationId 重复：' + opId + '（已用于 ' + opIds.get(opId) + '）');
    else opIds.set(opId, ctx);
    if (!Array.isArray(op.tags) || op.tags.length === 0) opErrors.push(ctx + ' 缺少 tags');
    else for (const tag of op.tags) if (!tagNames.has(tag)) opErrors.push(ctx + ' 未在顶层 tags 声明：' + tag);
    if (typeof op.summary !== 'string' || op.summary.length === 0) opErrors.push(ctx + ' 缺少 summary');
    if (!op.responses || typeof op.responses !== 'object') { opErrors.push(ctx + ' 缺少 responses'); continue; }
    const statuses = Object.keys(op.responses).map(Number).filter((n) => !Number.isNaN(n));
    if (!statuses.some((s) => s >= 200 && s < 300)) opErrors.push(ctx + ' 缺少 2xx 成功响应');
    const params = op.parameters || [];
    const paramNames = new Set(params.map((param) => (param && param.name) || (param && param.$ref ? String(param.$ref).split('/').pop() : '')));
    const hasBody = !!op.requestBody;
    if (method === 'get' && op.requestBody) opErrors.push(ctx + ' GET 不应定义 requestBody（检索使用 POST 的显式接口）');
    for (const required of ['429', '503']) if (!op.responses[required]) opErrors.push(ctx + ' 缺少通用响应 ' + required);
    if (!(op.security && op.security.length === 0) && !op.responses['401']) opErrors.push(ctx + ' 缺少 401 响应');
    if (hasBody && !op.responses['422']) opErrors.push(ctx + ' 有请求体但缺少 422 响应');
    const resourceParams = [...p.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).filter((n) => n !== 'tenantId');
    if (resourceParams.length && !op.responses['404']) opErrors.push(ctx + ' 资源路径缺少 404 响应');
    if (method !== 'get' && !op.responses['409']) opErrors.push(ctx + ' 写操作缺少 409 响应');
    if (paramNames.has('IfMatch') && !op.responses['412']) opErrors.push(ctx + ' 使用 If-Match 但缺少 412 响应');
    if (!paramNames.has('XRequestId')) opErrors.push(ctx + ' 缺少 X-Request-ID 参数');
    if (!paramNames.has('Traceparent')) opErrors.push(ctx + ' 缺少 traceparent 参数');
    operations.push({
      method: method.toUpperCase(),
      path: p,
      operationId: opId,
      tags: op.tags || [],
      idempotency: paramNames.has('IdempotencyKey'),
      ifMatch: paramNames.has('IfMatch'),
      successStatuses: statuses.filter((s) => s >= 200 && s < 300).sort((a, b) => a - b),
      security: op.security,
    });
  }
}
expect(opErrors.length === 0, 'OpenAPI 操作问题：\n    - ' + opErrors.slice(0, 40).join('\n    - '));
info('路由：' + Object.keys(openapi.paths || {}).length + ' 条路径 / ' + operations.length + ' 个操作，operationId 唯一');

// 与 openapi.json 生成物一致性
if (WRITE_JSON) {
  fs.writeFileSync(OPENAPI_JSON, JSON.stringify(openapi, null, 2) + '\n');
  info('已由 openapi.yaml 重新生成 contracts/openapi.json');
} else if (!fs.existsSync(OPENAPI_JSON)) {
  warn('缺少 contracts/openapi.json 生成物；可运行 node scripts/contracts/check.mjs --write-openapi-json 生成');
} else {
  let companion = null;
  try { companion = JSON.parse(fs.readFileSync(OPENAPI_JSON, 'utf8')); } catch (err) { fail('contracts/openapi.json 不是合法 JSON：' + err.message); }
  if (companion) {
    const diffs = diffPaths(openapi, companion);
    expect(diffs.length === 0, 'openapi.yaml 与 openapi.json 契约不一致：\n    - ' + diffs.slice(0, 20).join('\n    - '));
    const counts = [['paths', Object.keys(openapi.paths || {}).length, Object.keys(companion.paths || {}).length], ['schemas', Object.keys(openapi.components.schemas).length, Object.keys((companion.components && companion.components.schemas) || {}).length]];
    for (const [what, a, b] of counts) expect(a === b, what + ' 数量不一致：yaml=' + a + ' json=' + b);
    info('openapi.yaml 与 openapi.json 路由和结构一致');
  }
}

function diffPaths(a, b) {
  const diffs = [];
  if (a.openapi !== b.openapi) diffs.push('openapi 版本不同：' + a.openapi + ' vs ' + b.openapi);
  const sa = (a.servers || []).map((s) => s.url).join(',');
  const sb = (b.servers || []).map((s) => s.url).join(',');
  if (sa !== sb) diffs.push('servers 不同：' + sa + ' vs ' + sb);
  const pa = Object.keys(a.paths || {});
  const pb = Object.keys(b.paths || {});
  for (const p of pa) if (!pb.includes(p)) diffs.push('json 缺少路径 ' + p);
  for (const p of pb) if (!pa.includes(p)) diffs.push('yaml 缺少路径 ' + p);
  for (const p of pa) {
    if (!b.paths || !b.paths[p]) continue;
    const ma = Object.keys(a.paths[p]).filter((k) => METHODS.has(k)).sort();
    const mb = Object.keys(b.paths[p]).filter((k) => METHODS.has(k)).sort();
    if (ma.join(',') !== mb.join(',')) { diffs.push('路径方法不同 ' + p); continue; }
    for (const m of ma) {
      const oa = a.paths[p][m];
      const ob = b.paths[p][m];
      const id = m.toUpperCase() + ' ' + p;
      for (const key of ['operationId', 'security', 'parameters', 'requestBody', 'responses']) {
        if (!isDeepStrictEqual(oa[key], ob[key])) diffs.push(key + ' 不同 ' + id);
      }
    }
  }
  for (const section of ['schemas', 'parameters', 'responses', 'headers', 'securitySchemes']) {
    const aa = a.components?.[section] ?? {};
    const bb = b.components?.[section] ?? {};
    for (const name of new Set([...Object.keys(aa), ...Object.keys(bb)])) {
      if (!isDeepStrictEqual(aa[name], bb[name])) diffs.push('components.' + section + '.' + name + ' 不同');
    }
  }
  return diffs;
}

// 与基线清单比对
let manifest = null;
if (!fs.existsSync(MANIFEST_FILE)) {
  fail('缺少 scripts/contracts/contract-manifest.json 基线清单');
} else {
  try { manifest = JSON.parse(fs.readFileSync(MANIFEST_FILE, 'utf8')); } catch (err) { fail('contract-manifest.json 不是合法 JSON：' + err.message); }
}
if (manifest) {
  const manifestOps = new Map(manifest.routes.map((r) => [r.method + ' ' + r.path, r]));
  const actualOps = new Map(operations.map((op) => [op.method + ' ' + op.path, op]));
  const missing = [...manifestOps.keys()].filter((k) => !actualOps.has(k));
  const extra = [...actualOps.keys()].filter((k) => !manifestOps.has(k));
  expect(missing.length === 0, 'OpenAPI 缺少基线路由（API_DESIGN 3.1/3.4）：\n    - ' + missing.join('\n    - '));
  expect(extra.length === 0, 'OpenAPI 存在基线清单外路由：\n    - ' + extra.join('\n    - '));
  const mismatches = [];
  for (const [key, base] of manifestOps) {
    const actual = actualOps.get(key);
    if (!actual) continue;
    if (actual.operationId !== base.operationId) mismatches.push(key + ' operationId：' + actual.operationId + ' != ' + base.operationId);
    if (actual.tags[0] !== base.tag) mismatches.push(key + ' tag：' + actual.tags[0] + ' != ' + base.tag);
    if (actual.idempotency !== !!base.idempotency) mismatches.push(key + ' Idempotency-Key 声明与基线不一致');
    if (actual.ifMatch !== !!base.ifMatch) mismatches.push(key + ' If-Match 声明与基线不一致');
    if (actual.successStatuses.join(',') !== base.successStatuses.join(',')) mismatches.push(key + ' 成功状态码不一致：' + actual.successStatuses + ' != ' + base.successStatuses);
  }
  expect(mismatches.length === 0, 'OpenAPI 与基线清单字段不一致：\n    - ' + mismatches.slice(0, 30).join('\n    - '));
  const counts = manifest.counts;
  expect(operations.length === counts.routesTotal, '路由数 ' + operations.length + ' != 基线 ' + counts.routesTotal);
  const tableOps = manifest.routes.filter((r) => r.source === 'table').length;
  const proseOps = manifest.routes.filter((r) => r.source === 'prose').length;
  expect(tableOps === counts.routesFromTable, '3.1 表路由数不一致');
  expect(proseOps === counts.routesFromProse, '正文补充路由数不一致');
  info('与基线清单一致：' + operations.length + ' 条路由（§3.1 表 ' + tableOps + ' + §3.4 正文 ' + proseOps + '）');
}

// ===========================================================================
// 4. JSON Schema 与事件
// ===========================================================================
section('JSON Schema 与事件（contracts/jsonschema, contracts/events）');

const registry = new Map(); // $id -> { file, doc }
if (!fs.existsSync(MVP_SCHEMA)) {
  fail('缺少 contracts/jsonschema/mvp.v1.schema.json');
} else {
  try { mvp = JSON.parse(fs.readFileSync(MVP_SCHEMA, 'utf8')); } catch (err) { fail('mvp.v1.schema.json 不是合法 JSON：' + err.message); }
}
if (mvp) {
  expect(mvp.$schema === 'https://json-schema.org/draft/2020-12/schema', '$schema 必须为 draft 2020-12，实际：' + mvp.$schema);
  expect(typeof mvp.$id === 'string' && mvp.$id.startsWith('https://schemas.aihr.example/'), '$id 缺失或不稳定：' + mvp.$id);
  expect(mvp.$defs && typeof mvp.$defs === 'object', '$defs 缺失');
  const defNames = Object.keys(mvp.$defs || {});
  expect(defNames.length > 1, '$defs 至少应包含信封和事件 payload');
  expect(defNames.includes('cloudEventV1'), '$defs 缺少 cloudEventV1');
  registry.set(mvp.$id, { file: MVP_SCHEMA, doc: mvp });
  const errors = [];
  for (const [name, def] of Object.entries(mvp.$defs || {})) validateSchemaNode(def, '$defs.' + name, errors);
  expect(errors.length === 0, 'mvp.v1.schema.json 结构问题：\n    - ' + errors.slice(0, 30).join('\n    - '));
  info('mvp.v1.schema.json：' + defNames.length + ' 个 $defs（含 cloudEventV1）');
}

// 事件 Schema 文件
eventFiles = fs.existsSync(EVENTS_DIR)
  ? fs.readdirSync(EVENTS_DIR).filter((f) => f.endsWith('.json') && f !== 'index.json').sort()
  : [];
const eventSchemas = new Map(); // type -> { file, schema }
const eventErrors = [];
const seenIds = new Set();
for (const file of eventFiles) {
  const full = path.join(EVENTS_DIR, file);
  let schema = null;
  try { schema = JSON.parse(fs.readFileSync(full, 'utf8')); } catch (err) { eventErrors.push(file + ' 不是合法 JSON：' + err.message); continue; }
  if (!schema.$id || typeof schema.$id !== 'string') { eventErrors.push(file + ' 缺少 $id'); continue; }
  if (seenIds.has(schema.$id)) eventErrors.push('重复的 $id：' + schema.$id);
  seenIds.add(schema.$id);
  registry.set(schema.$id, { file: full, doc: schema });
  const errors = [];
  validateSchemaNode(schema, file, errors);
  if (errors.length) eventErrors.push(...errors.map((e) => file + e));
  const type = schema.properties && schema.properties.type && schema.properties.type.const;
  if (typeof type !== 'string') eventErrors.push(file + ' 缺少 data/type const');
  else eventSchemas.set(type, { file, schema });
  if (!schema.allOf || !schema.allOf.some((s) => typeof s.$ref === 'string' && s.$ref.includes('cloudEventV1'))) {
    eventErrors.push(file + ' 必须通过 allOf 引用 mvp.v1.schema.json#/$defs/cloudEventV1');
  }
  const dataRef = schema.properties && schema.properties.data && schema.properties.data.$ref;
  if (typeof dataRef !== 'string' || !dataRef.includes('mvp.v1.schema.json#/$defs/')) {
    eventErrors.push(file + ' data 必须引用 mvp.v1.schema.json 的 $defs');
  }
  if (schema.properties && schema.properties.source && typeof schema.properties.source.const !== 'string') eventErrors.push(file + ' source 必须为稳定 const');
  const required = schema.required || [];
  for (const field of ['type', 'source', 'data']) if (!required.includes(field)) eventErrors.push(file + ' required 缺少 ' + field);
}
expect(eventErrors.length === 0, '事件 Schema 问题：\n    - ' + eventErrors.slice(0, 40).join('\n    - '));
info('事件 Schema：' + eventFiles.length + ' 个独立文件，' + eventSchemas.size + ' 个 type');

// 解析所有 $ref（跨文件 / $id 注册表）
const refProblems = [];
function resolveRef(baseDoc, baseFile, ref) {
  if (ref.startsWith('#')) return jsonPointer(baseDoc, ref.slice(1));
  const hashAt = ref.indexOf('#');
  const base = hashAt >= 0 ? ref.slice(0, hashAt) : ref;
  const pointer = hashAt >= 0 ? ref.slice(hashAt + 1) : '';
  if (base === '') return jsonPointer(baseDoc, pointer);
  if (registry.has(base)) return jsonPointer(registry.get(base).doc, pointer);
  let filePath = null;
  if (base.startsWith('https://') || base.startsWith('http://')) return undefined;
  filePath = path.resolve(path.dirname(baseFile), base);
  if (fs.existsSync(filePath)) {
    try {
      const doc = JSON.parse(fs.readFileSync(filePath, 'utf8'));
      return jsonPointer(doc, pointer);
    } catch (err) { return undefined; }
  }
  return undefined;
}

const docsToScan = [];
if (mvp) docsToScan.push({ file: MVP_SCHEMA, doc: mvp, label: 'mvp.v1.schema.json' });
for (const entry of eventSchemas.values()) docsToScan.push({ file: path.join(EVENTS_DIR, entry.file), doc: entry.schema, label: entry.file });
for (const { file, doc, label } of docsToScan) {
  walkRefs(doc, (ref, pointer) => {
    const resolved = resolveRef(doc, file, ref);
    if (resolved === undefined) refProblems.push(label + ' ' + pointer + '：无法解析 $ref ' + ref);
  });
}
expect(refProblems.length === 0, '存在无法解析的 $ref：\n    - ' + refProblems.slice(0, 30).join('\n    - '));

// 事件目录映射
const indexFile = path.join(EVENTS_DIR, 'index.json');
let eventIndex = null;
if (!fs.existsSync(indexFile)) {
  fail('缺少 contracts/events/index.json 事件目录映射');
} else {
  try { eventIndex = JSON.parse(fs.readFileSync(indexFile, 'utf8')); } catch (err) { fail('events/index.json 不是合法 JSON：' + err.message); }
}
if (eventIndex) {
  const mapped = new Map((eventIndex.events || []).map((e) => [e.type, e]));
  const idxErrors = [];
  if (mapped.size !== (eventIndex.events || []).length) idxErrors.push('事件目录存在重复 type');
  for (const [type, entry] of mapped) {
    if (!entry.schema) idxErrors.push(type + ' 缺少 schema 文件映射');
    else if (!fs.existsSync(path.join(EVENTS_DIR, entry.schema))) idxErrors.push(type + ' 映射的 schema 文件不存在：' + entry.schema);
    if (!entry.$defs) idxErrors.push(type + ' 缺少 $defs 映射');
    if (!entry.natsSubject || !/^hr\.v1\.[a-z0-9_.]+$/.test(entry.natsSubject)) idxErrors.push(type + ' natsSubject 非法：' + entry.natsSubject);
    const schemaEntry = eventSchemas.get(type);
    if (!schemaEntry) idxErrors.push(type + ' 在事件目录中但缺少 Schema（type const 未出现在 events/*.json）');
    else if (entry.schema && schemaEntry.file !== entry.schema) idxErrors.push(type + ' 目录映射文件与 Schema 文件不一致');
    if (schemaEntry && entry.$defs) {
      const ref = schemaEntry.schema.properties && schemaEntry.schema.properties.data && schemaEntry.schema.properties.data.$ref;
      if (typeof ref !== 'string' || !ref.endsWith('$defs/' + entry.$defs)) idxErrors.push(type + ' data $ref 与目录 $defs 不一致');
    }
  }
  for (const type of eventSchemas.keys()) if (!mapped.has(type)) idxErrors.push('事件 Schema type 未登记到 events/index.json：' + type);
  expect(idxErrors.length === 0, '事件目录映射问题：\n    - ' + idxErrors.slice(0, 30).join('\n    - '));

  // 每个事件 type 都能定位到 Schema 或目录映射
  const allTypes = new Set([...eventSchemas.keys(), ...mapped.keys()]);
  if (manifest) {
    const missingEvents = manifest.events.filter((e) => !allTypes.has(e.type));
    expect(missingEvents.length === 0, '基线事件未出现在 Schema 或事件目录映射中：\n    - ' + missingEvents.map((e) => e.type).join('\n    - '));
    const extraEvents = [...allTypes].filter((t) => !manifest.events.some((e) => e.type === t));
    expect(extraEvents.length === 0, '存在基线清单外事件：\n    - ' + extraEvents.join('\n    - '));
    expect((eventIndex.events || []).length === manifest.counts.events, '事件数与基线不一致：' + (eventIndex.events || []).length + ' != ' + manifest.counts.events);
    for (const base of manifest.events) {
      const entry = mapped.get(base.type);
      if (entry && entry.$defs !== base.$defs) fail('事件 ' + base.type + ' 的 $defs 与基线不一致');
    }
  }
  // 代码中实际出现的 CloudEvents type 必须登记到基线清单，否则事件契约会静默漂移
  // （消费者按 type 过滤，未登记的 type 意味着文档与实际投递的事件不一致）。
  if (manifest) {
    const producedTypes = new Set();
    const walk = (dir) => {
      for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
        const full = path.join(dir, entry.name);
        if (entry.isDirectory()) {
          if (entry.name === 'node_modules' || entry.name === 'testdata') continue;
          walk(full);
        } else if (entry.name.endsWith('.go') && !entry.name.endsWith('_test.go')) {
          const source = fs.readFileSync(full, 'utf8');
          for (const match of source.matchAll(/"(com\.aihr\.[a-z0-9_.]+\.v\d+)"/g)) producedTypes.add(match[1]);
        }
      }
    };
    walk(path.join(ROOT, 'internal'));
    const documented = new Set(manifest.events.map((e) => e.type));
    const undocumented = [...producedTypes].filter((type) => !documented.has(type));
    expect(
      undocumented.length === 0,
      '代码生产的事件未登记到基线清单：\n    - ' + undocumented.join('\n    - '),
    );
    const unused = [...documented].filter((type) => !producedTypes.has(type));
    expect(unused.length === 0, '基线清单中的事件未在代码中出现：\n    - ' + unused.join('\n    - '));
  }
  if (manifest) {
    const eventFileErrors = [];
    for (const base of manifest.events) {
      const file = path.join(EVENTS_DIR, base.schema);
      if (!fs.existsSync(file)) { eventFileErrors.push('缺少事件 Schema 文件：' + base.schema + '（' + base.type + '）'); continue; }
      let schema = null;
      try { schema = JSON.parse(fs.readFileSync(file, 'utf8')); } catch (err) { eventFileErrors.push(base.schema + ' 不是合法 JSON'); continue; }
      const declaredType = schema.properties && schema.properties.type && schema.properties.type.const;
      if (declaredType !== base.type) eventFileErrors.push(base.schema + ' 的 type const 与基线事件类型不一致：' + declaredType + ' != ' + base.type);
      const declaredSource = schema.properties && schema.properties.source && schema.properties.source.const;
      if (declaredSource !== base.source) eventFileErrors.push(base.schema + ' 的 source const 与基线不一致：' + declaredSource + ' != ' + base.source);
    }
    expect(eventFileErrors.length === 0, '事件 Schema 与基线不一致：\n    - ' + eventFileErrors.slice(0, 20).join('\n    - '));
  }
  info('事件目录映射：' + mapped.size + ' 个事件 type（含 NATS subject）');

  // 每个 payload $defs 至少被一个事件引用
  if (mvp) {
    const usedDefs = new Set();
    for (const entry of eventSchemas.values()) {
      const ref = entry.schema.properties && entry.schema.properties.data && entry.schema.properties.data.$ref;
      if (typeof ref === 'string') usedDefs.add(ref.split('$defs/').pop());
    }
    const unused = Object.keys(mvp.$defs).filter((name) => name !== 'cloudEventV1' && !usedDefs.has(name));
    expect(unused.length === 0, '存在未被任何事件引用的 $defs：\n    - ' + unused.join('\n    - '));
  }
}

// ===========================================================================
// 5. Proto 校验
// ===========================================================================
section('Proto（contracts/proto/hr/v1）');

const SCALAR_TYPES = new Set(['double', 'float', 'int32', 'int64', 'uint32', 'uint64', 'sint32', 'sint64', 'fixed32', 'fixed64', 'sfixed32', 'sfixed64', 'bool', 'string', 'bytes']);

function stripProtoComments(text) {
  return text.replace(/\/\*[\s\S]*?\*\//g, ' ').replace(/\/\/[^\n]*/g, ' ');
}

function parseProto(text, file) {
  const errors = [];
  const src = stripProtoComments(text);
  const syntax = (src.match(/\bsyntax\s*=\s*"([^"]+)"\s*;/) || [])[1];
  const packageName = (src.match(/\bpackage\s+([A-Za-z_][\w.]*)\s*;/) || [])[1];
  const goPackage = (src.match(/option\s+go_package\s*=\s*"([^"]+)"/) || [])[1];
  const imports = [...src.matchAll(/\bimport\s+(?:"([^"]+)"|public\s+"([^"]+)")\s*;/g)].map((m) => m[1] || m[2]);
  // 括号平衡（字符串外的花括号）
  let depth = 0;
  let inString = false;
  for (let i = 0; i < src.length; i++) {
    const ch = src[i];
    if (inString) {
      if (ch === '\\') { i++; continue; }
      if (ch === '"') inString = false;
      continue;
    }
    if (ch === '"') { inString = true; continue; }
    if (ch === '{') depth++;
    if (ch === '}') { depth--; if (depth < 0) errors.push(file + '：花括号提前闭合'); }
  }
  if (depth !== 0) errors.push(file + '：花括号不平衡（剩余 ' + depth + ' 个未闭合）');
  const services = [];
  for (const sm of src.matchAll(/\bservice\s+(\w+)\s*\{([\s\S]*?)\}/g)) {
    const methods = [...sm[2].matchAll(/\brpc\s+(\w+)\s*\(\s*([\w.]+)\s*\)\s*returns\s*\(\s*([\w.]+)\s*\)\s*;/g)].map((m) => ({ name: m[1], request: m[2], response: m[3] }));
    services.push({ name: sm[1], methods });
  }
  const messages = [];
  for (const mm of src.matchAll(/\bmessage\s+(\w+)\s*\{([\s\S]*?)\}/g)) {
    const body = mm[2];
    const fields = [...body.matchAll(/(?:(optional|repeated)\s+)?([\w.]+)\s+(\w+)\s*=\s*(\d+)\s*;/g)].map((f) => ({ label: f[1] || '', type: f[2], name: f[3], number: Number(f[4]) }));
    messages.push({ name: mm[1], fields });
  }
  return { file, syntax, packageName, goPackage, imports, services, messages, errors };
}

protoTexts = new Map();
const protoErrors = [];
for (const file of fs.existsSync(PROTO_DIR) ? fs.readdirSync(PROTO_DIR).filter((f) => f.endsWith('.proto')).sort() : []) {
  protoTexts.set(file, fs.readFileSync(path.join(PROTO_DIR, file), 'utf8'));
}
if (manifest) {
  const expectedFiles = manifest.proto.files.map((f) => f.file);
  for (const file of expectedFiles) if (!protoTexts.has(file)) protoErrors.push('缺少 proto 文件：' + file);
  for (const file of protoTexts.keys()) if (!expectedFiles.includes(file)) protoErrors.push('存在基线外 proto 文件：' + file);
}
const parsedProtos = new Map();
for (const [file, text] of protoTexts) {
  const parsed = parseProto(text, file);
  parsedProtos.set(file, parsed);
  protoErrors.push(...parsed.errors);
  if (parsed.syntax !== 'proto3') protoErrors.push(file + '：syntax 必须为 proto3');
  if (manifest) {
    if (parsed.packageName !== manifest.proto.package) protoErrors.push(file + '：package 必须为 ' + manifest.proto.package + '，实际 ' + parsed.packageName);
    if (parsed.goPackage !== manifest.proto.goPackage) protoErrors.push(file + '：go_package 与文档不一致：' + parsed.goPackage);
    for (const imp of parsed.imports) if (!manifest.proto.imports.includes(imp)) protoErrors.push(file + '：基线外 import ' + imp);
    if (parsed.imports.includes('google/protobuf/timestamp.proto') && !/google\.protobuf\.Timestamp/.test(text)) protoErrors.push(file + '：导入了 timestamp 但未使用');
    if (/google\.protobuf\.Timestamp/.test(text) && !parsed.imports.includes('google/protobuf/timestamp.proto')) protoErrors.push(file + '：使用 Timestamp 但缺少 import');
  }
  // 字段号检查
  const definedMessages = new Set(parsed.messages.map((m) => m.name));
  for (const msg of parsed.messages) {
    const numbers = new Set();
    const names = new Set();
    for (const field of msg.fields) {
      if (!Number.isInteger(field.number) || field.number < 1 || field.number > 536870911) protoErrors.push(file + '：' + msg.name + '.' + field.name + ' 字段号越界：' + field.number);
      if (field.number >= 19000 && field.number <= 19999) protoErrors.push(file + '：' + msg.name + '.' + field.name + ' 使用了保留字段号区间');
      if (numbers.has(field.number)) protoErrors.push(file + '：' + msg.name + ' 字段号重复：' + field.number);
      numbers.add(field.number);
      if (names.has(field.name)) protoErrors.push(file + '：' + msg.name + ' 字段名重复：' + field.name);
      names.add(field.name);
      if (field.label !== '' && field.label !== 'optional' && field.label !== 'repeated') protoErrors.push(file + '：' + msg.name + '.' + field.name + ' label 非法');
      if (!SCALAR_TYPES.has(field.type) && !field.type.startsWith('google.protobuf.') && !definedMessages.has(field.type) && !(manifest && manifest.proto.messages.some((m) => m.name === field.type))) {
        protoErrors.push(file + '：' + msg.name + '.' + field.name + ' 引用未定义类型：' + field.type);
      }
    }
  }
  for (const svc of parsed.services) {
    for (const method of svc.methods) {
      for (const type of [method.request, method.response]) {
        if (!definedMessages.has(type) && !(manifest && manifest.proto.messages.some((m) => m.name === type))) protoErrors.push(file + '：' + svc.name + '.' + method.name + ' 引用未定义消息：' + type);
      }
    }
  }
}
expect(protoErrors.length === 0, 'Proto 问题：\n    - ' + protoErrors.slice(0, 40).join('\n    - '));

// 与文档基线（services / messages / 字段号）比对
if (manifest) {
  const cmpErrors = [];
  const parsedByName = new Map();
  for (const parsed of parsedProtos.values()) {
    for (const msg of parsed.messages) {
      if (parsedByName.has(msg.name)) cmpErrors.push('消息重复定义：' + msg.name);
      parsedByName.set(msg.name, { ...msg, file: parsed.file });
    }
  }
  for (const base of manifest.proto.messages) {
    const actual = parsedByName.get(base.name);
    if (!actual) { cmpErrors.push('缺少消息：' + base.name); continue; }
    if (actual.file !== base.file) cmpErrors.push('消息 ' + base.name + ' 应位于 ' + base.file + '，实际 ' + actual.file);
    if (actual.fields.length !== base.fields.length) { cmpErrors.push('消息 ' + base.name + ' 字段数不一致：' + actual.fields.length + ' != ' + base.fields.length); continue; }
    for (let i = 0; i < base.fields.length; i++) {
      const a = actual.fields[i];
      const b = base.fields[i];
      if (a.name !== b.name || a.number !== b.number || a.type !== b.type || a.label !== b.label) {
        cmpErrors.push('消息 ' + base.name + ' 第 ' + (i + 1) + ' 个字段与文档草案不一致：' + JSON.stringify(a) + ' != ' + JSON.stringify(b));
      }
    }
  }
  for (const name of parsedByName.keys()) if (!manifest.proto.messages.some((m) => m.name === name)) cmpErrors.push('存在基线外消息：' + name);
  for (const base of manifest.proto.services) {
    const fileParsed = parsedProtos.get(base.file);
    const svc = fileParsed && fileParsed.services.find((s) => s.name === base.name);
    if (!svc) { cmpErrors.push('缺少服务：' + base.name + '（' + base.file + '）'); continue; }
    if (svc.methods.length !== base.methods.length) { cmpErrors.push('服务 ' + base.name + ' 方法数不一致'); continue; }
    for (let i = 0; i < base.methods.length; i++) {
      const a = svc.methods[i];
      const b = base.methods[i];
      if (a.name !== b.name || a.request !== b.request || a.response !== b.response) cmpErrors.push('服务 ' + base.name + ' 方法顺序/签名与文档草案不一致：' + JSON.stringify(a) + ' != ' + JSON.stringify(b));
    }
  }
  expect(cmpErrors.length === 0, 'Proto 与文档基线不一致：\n    - ' + cmpErrors.slice(0, 40).join('\n    - '));
  const protoMsgs = [...parsedByName.values()];
  const protoMethods = [...parsedProtos.values()].reduce((n, p) => n + p.services.reduce((m, s) => m + s.methods.length, 0), 0);
  const protoServices = [...parsedProtos.values()].reduce((n, p) => n + p.services.length, 0);
  expect(protoServices === manifest.counts.protoServices, 'proto 服务数与基线不一致');
  expect(protoMethods === manifest.counts.protoMethods, 'proto RPC 数与基线不一致');
  expect(protoMsgs.length === manifest.counts.protoMessages, 'proto 消息数与基线不一致');
  info('proto：' + parsedProtos.size + ' 个文件 / ' + protoServices + ' 个服务 / ' + protoMethods + ' 个 RPC / ' + protoMsgs.length + ' 个消息，字段号与文档草案一致');
}

// ===========================================================================
// 汇总
// ===========================================================================
function coverageByTag() {
  const map = new Map();
  for (const op of operations) {
    const tag = (op.tags && op.tags[0]) || 'unknown';
    map.set(tag, (map.get(tag) || 0) + 1);
  }
  return [...map.entries()].sort((a, b) => (a[0] < b[0] ? -1 : 1));
}

function finish() {
  const summary = [];
  if (openapi) {
    const tags = coverageByTag();
    summary.push('路由 ' + operations.length + '（' + Object.keys(openapi.paths).length + ' 条路径，覆盖 ' + tags.length + ' 个领域）');
  }
  if (eventFiles.length) summary.push('事件 ' + eventFiles.length);
  if (protoTexts.size) summary.push('proto ' + protoTexts.size + ' 文件');
  if (mvp) summary.push('$defs ' + Object.keys(mvp.$defs || {}).length);
  if (!QUIET && summary.length) console.log('\n契约规模：' + summary.join('；'));
  if (!QUIET && warnings.length) {
    console.log('\n提示（非失败）：');
    for (const w of warnings) console.log('  - ' + w);
  }
  if (failures.length === 0) {
    console.log('\n校验通过：' + checks + ' 项检查，0 失败（' + (warnings.length ? warnings.length + ' 条提示' : '无提示') + '）');
    process.exit(0);
  }
  console.log('\n校验失败：' + failures.length + ' 项问题');
  for (const f of failures) console.log('  ✗ ' + f);
  process.exit(1);
}

finish();
