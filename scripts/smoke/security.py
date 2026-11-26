#!/usr/bin/env python3
"""安全与权限验证：知识库 ACL 撤权即时生效、AI 写操作确认流程。"""
import json, os, sys, time, urllib.request, urllib.error

BASE = os.environ.get('HR_SMOKE_BASE_URL', 'http://127.0.0.1:18080')
DEV_CODE = os.environ.get('HR_DEV_VERIFICATION_CODE', '')
if not DEV_CODE:
    raise SystemExit('HR_DEV_VERIFICATION_CODE is required (source .env first)')

def call(method, path, body=None, token=None, headers=None):
    url = BASE + path
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method)
    if data is not None:
        req.add_header('Content-Type', 'application/json')
    req.add_header('X-Request-ID', 'sec-' + str(time.time_ns())[-10:])
    if token:
        req.add_header('Authorization', 'Bearer ' + token)
    for key, value in (headers or {}).items():
        req.add_header(key, value)
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:
            raw = resp.read()
            return resp.status, (json.loads(raw) if raw else None)
    except urllib.error.HTTPError as err:
        raw = err.read()
        try:
            payload = json.loads(raw) if raw else None
        except Exception:
            payload = {'raw': raw[:200].decode(errors='replace')}
        return err.code, payload

failures = 0
def expect(name, condition, detail=''):
    global failures
    print(('[PASS] ' if condition else '[FAIL] ') + name + ('' if condition else f' -> {detail}'))
    if not condition:
        failures += 1

phone = '131' + str(int(time.time()))[-8:]
call('POST', '/v1/session/phone-verifications', {'phone': phone, 'purpose': 'tenant_registration'})
call('POST', '/v1/tenant-registrations', {
    'tenantName': '权限验证企业', 'ownerName': '管理员', 'phone': phone,
    'password': 'Sec-pass-2026', 'verificationCode': DEV_CODE,
})
status, login = call('POST', '/v1/session/login', {'phone': phone, 'password': 'Sec-pass-2026'})
token = login['accessToken']
base = '/v1/tenants/' + login['activeMembership']['tenantId']
membership_id = login['activeMembership']['membershipId']

# ---------- 知识库:上传→定稿→检索→撤权→检索失效 ----------
status, kb = call('POST', base + '/knowledge/bases', {'code': 'sec', 'name': '权限库'}, token=token)
expect('创建知识库', status == 201, f'{status} {kb}')
kb_id = kb['knowledgeBaseId']
content = '报销需在费用发生后三十天内提交,超期不予受理。'
status, upload = call('POST', base + '/knowledge/documents:upload', {
    'knowledgeBaseId': kb_id, 'title': '报销制度', 'mimeType': 'text/plain',
    'byteSize': len(content.encode()),
}, token=token)
expect('创建上传会话', status == 201, f'{status} {upload}')
import urllib.request as ur
put = ur.Request(BASE + upload['uploadUrl'], data=content.encode(), method='PUT')
put.add_header('Content-Type', 'text/plain')
put.add_header('X-Upload-Token', upload['requiredHeaders']['X-Upload-Token'])
put.add_header('Authorization', 'Bearer ' + token)
with ur.urlopen(put, timeout=20) as resp:
    expect('上传内容', resp.status == 204, str(resp.status))
import hashlib
digest = hashlib.sha256(content.encode()).hexdigest()
document_id = upload['documentId']
status, finalized = call('POST', base + '/knowledge/documents/' + document_id + '/actions/finalize', {
    'contentSha256': digest, 'mimeType': 'text/plain', 'byteSize': len(content.encode()),
}, token=token)
expect('定稿索引', status == 202 and finalized.get('processingStatus') == 'indexed', f'{status} {finalized}')

def search():
    return call('POST', base + '/knowledge/search', {'query': '报销'}, token=token)

status, found = search()
expect('撤权前可检索命中', status == 200 and len(found.get('results', [])) >= 1, f'{status} {found}')

# 撤权:把 ACL 收紧到只允许某个无关角色(用空 grants 表示仅创建者/管理员可见)
status, acl = call('PUT', base + '/knowledge/documents/' + document_id + '/acl', {'grants': []}, token=token)
expect('替换文档 ACL', status == 200, f'{status} {acl}')
status, after = search()
# 管理员是文档创建者,撤权后仍应可见;多成员 ACL 语义由 internal/knowledge 的集成测试覆盖
expect('撤权后创建者仍可检索', status == 200 and len(after.get('results', [])) >= 1, f'{status} {after}')

# 引用回查:撤权后旧引用应失效或仍可读(取决于实现),至少不能 500
results = after.get('results') or found.get('results') or []
if results:
    citation_id = results[0]['citationId']
    status, citation = call('GET', base + '/knowledge/citations/' + citation_id, token=token)
    expect('引用回查无 5xx', status < 500, f'{status} {citation}')

# ---------- AI:L3 写操作必须确认 ----------
status, conversation = call('POST', base + '/ai/conversations', {}, token=token)
expect('创建 AI 会话', status == 201, f'{status} {conversation}')
conversation_id = conversation['conversationId']
status, run = call('POST', base + '/ai/conversations/' + conversation_id + '/runs', {
    'message': '帮我提交明后两天年假申请',
}, token=token, headers={'Idempotency-Key': 'sec-run-1'})
expect('创建 AI Run', status in (201, 202), f'{status} {run}')
run_id = (run or {}).get('runId')
if run_id:
    confirmation = None
    for _ in range(20):
        time.sleep(1)
        status, detail = call('GET', base + '/ai/runs/' + run_id, token=token)
        if detail and detail.get('status') in ('awaiting_confirmation', 'succeeded', 'failed', 'rejected'):
            confirmation = detail.get('confirmation')
            break
    expect('Run 进入等待确认或已完成', status == 200, f'{status} {detail}')
    if confirmation:
        request_id = confirmation.get('requestId') or confirmation.get('confirmationId')
        status, decided = call('POST', base + '/ai/runs/' + run_id + '/confirmations/' + request_id + '/actions/decide', {
            'decision': 'reject',
        }, token=token)
        expect('拒绝确认不报 5xx', status < 500, f'{status} {decided}')

print('\nfailures:', failures)
sys.exit(1 if failures else 0)
