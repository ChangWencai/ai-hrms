#!/usr/bin/env python3
"""端到端冒烟：注册/登录/组织/员工/分析/通知/知识库/AI/假勤/流程预置。

Prerequisites: a running gateway. Source the repository .env first so the dev
verification code and base URL are available:

    set -a; . ./.env; set +a; python3 scripts/smoke/smoke.py
"""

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
    req.add_header('X-Request-ID', 'smoke-' + str(time.time_ns())[-10:])
    if token:
        req.add_header('Authorization', 'Bearer ' + token)
    for key, value in (headers or {}).items():
        req.add_header(key, value)
    try:
        with urllib.request.urlopen(req, timeout=20) as resp:
            raw = resp.read()
            return resp.status, (json.loads(raw) if raw else None)
    except urllib.error.HTTPError as err:
        raw = err.read()
        try:
            payload = json.loads(raw) if raw else None
        except Exception:
            payload = {'raw': raw[:200].decode(errors='replace')}
        return err.code, payload

def check(name, condition, detail=''):
    status = 'PASS' if condition else 'FAIL'
    print(f'[{status}] {name}' + ('' if condition else f' -> {detail}'))
    return condition

failures = 0
def expect(name, condition, detail=''):
    global failures
    if not check(name, condition, detail):
        failures += 1

phone = '139' + str(int(time.time()))[-8:]
call('POST', '/v1/session/phone-verifications', {'phone': phone, 'purpose': 'tenant_registration'})
status, reg = call('POST', '/v1/tenant-registrations', {
    'tenantName': '冒烟测试企业', 'ownerName': '冒烟管理员', 'phone': phone,
    'password': 'Smoke-pass-2026', 'verificationCode': DEV_CODE,
})
expect('注册租户', status == 201, f'{status} {reg}')
status, login = call('POST', '/v1/session/login', {'phone': phone, 'password': 'Smoke-pass-2026'})
expect('登录获取令牌', status == 200 and login.get('accessToken'), f'{status} {login}')
token = login['accessToken']
tenant_id = login['activeMembership']['tenantId']
base = '/v1/tenants/' + tenant_id

status, session = call('GET', '/v1/session', token=token)
expect('会话信息', status == 200 and session['activeMembership']['tenantId'] == tenant_id, f'{status} {session}')
expect('会话含自助权限', 'notification.read' in session['permissions']['codes'], session['permissions']['codes'][:20])

status, catalog = call('GET', base + '/analytics/catalog', token=token)
expect('分析指标目录', status == 200 and len(catalog['items']) >= 5, f'{status} {catalog}')
metric_codes = [item['code'] for item in catalog['items']]

status, entities = call('GET', base + '/legal-entities', token=token)
expect('法人主体预置', status == 200 and len(entities['items']) == 1, f'{status} {entities}')
entity_id = entities['items'][0]['id']
status, dept = call('POST', base + '/departments', {'code': 'SMOKE', 'name': '冒烟部'}, token=token)
expect('创建部门', status == 201, f'{status} {dept}')
status, position = call('POST', base + '/positions', {'code': 'SMOKE-POS', 'title': '冒烟岗', 'departmentId': dept['id']}, token=token)
expect('创建岗位', status == 201, f'{status} {position}')
status, employee = call('POST', base + '/employees', {'displayName': '冒烟员工', 'workEmail': 'smoke' + str(int(time.time()))[-6:] + '@example.com'}, token=token)
expect('创建员工', status == 201, f'{status} {employee}')
status, employment = call('POST', base + '/employments', {
    'employeeId': employee['employeeId'], 'legalEntityId': entity_id,
    'departmentId': dept['id'], 'positionId': position['id'], 'hiredOn': '2026-01-05',
}, token=token)
expect('创建用工关系', status == 201, f'{status} {employment}')

status, query = call('POST', base + '/analytics/queries', {
    'metrics': ['workforce.headcount', 'workforce.new_hires', 'attendance.leave_days'],
    'fromDate': '2026-01-01', 'toDate': '2026-12-31',
}, token=token)
headcount = next((item for item in (query or {}).get('results', []) if item['code'] == 'workforce.headcount'), {})
expect('分析查询在职人数', status == 200 and headcount.get('total') == '1', f'{status} {query}')

status, inbox = call('GET', base + '/notifications', token=token)
expect('通知列表', status == 200 and inbox['unreadCount'] == 0, f'{status} {inbox}')

status, bases = call('POST', base + '/knowledge/bases', {'code': 'smoke', 'name': '冒烟知识库'}, token=token)
expect('创建知识库', status == 201, f'{status} {bases}')
content = '员工每年享有十天带薪年假。请假需直属上级审批后生效。'
status, upload = call('POST', base + '/knowledge/documents:upload', {
    'knowledgeBaseId': bases['knowledgeBaseId'], 'title': '年假制度',
    'mimeType': 'text/plain', 'byteSize': len(content.encode()),
}, token=token)
expect('创建上传会话', status == 201, f'{status} {upload}')
upload_url = upload['uploadUrl']
upload_token = upload['requiredHeaders']['X-Upload-Token']
req = urllib.request.Request(BASE + upload_url, data=content.encode(), method='PUT')
req.add_header('Content-Type', 'text/plain')
req.add_header('X-Upload-Token', upload_token)
req.add_header('Authorization', 'Bearer ' + token)
with urllib.request.urlopen(req, timeout=20) as resp:
    expect('上传文档内容', resp.status == 204, str(resp.status))
import hashlib
digest = hashlib.sha256(content.encode()).hexdigest()
status, finalized = call('POST', base + '/knowledge/documents/' + upload['documentId'] + '/actions/finalize', {
    'contentSha256': digest, 'mimeType': 'text/plain', 'byteSize': len(content.encode()),
}, token=token)
expect('文档定稿索引', status == 202 and finalized['processingStatus'] == 'indexed', f'{status} {finalized}')
status, search = call('POST', base + '/knowledge/search', {'query': '年假'}, token=token)
# 检索返回条数随索引与阈值策略变化，只断言命中且首条相关。
expect('知识检索命中', status == 200 and len(search['results']) >= 1, f'{status} {search}')
if search.get('results'):
    citation_id = search['results'][0]['citationId']
    status, citation = call('GET', base + '/knowledge/citations/' + citation_id, token=token)
    expect('引用回查', status == 200 and '年假' in citation['content'], f'{status} {citation}')

status, conversation = call('POST', base + '/ai/conversations', {'channel': 'web'}, token=token)
expect('创建 AI 会话', status == 201, f'{status} {conversation}')
status, run = call('POST', base + '/ai/conversations/' + conversation['conversationId'] + '/runs', {
    'message': '公司年假制度是怎么规定的？',
}, token=token, headers={'Idempotency-Key': 'smoke-run-' + str(int(time.time()))[-8:]})
expect('创建 AI Run', status == 202 and run['status'] == 'queued', f'{status} {run}')
final_status = None
for _ in range(20):
    time.sleep(0.5)
    status, run_view = call('GET', base + '/ai/runs/' + run['runId'], token=token)
    final_status = (run_view or {}).get('status')
    if final_status in ('succeeded', 'failed', 'rejected'):
        break
expect('AI Run 完成', final_status == 'succeeded', f'{status} {run_view}')
expect('AI 回答含引用', bool((run_view or {}).get('citations')), json.dumps(run_view, ensure_ascii=False)[:400])
req = urllib.request.Request(BASE + base + '/ai/runs/' + run['runId'] + '/events')
req.add_header('Authorization', 'Bearer ' + token)
uuid = urllib.request.urlopen(req, timeout=20)
stream = uuid.read().decode()
expect('Run 事件流可读', uuid.status == 200 and 'event: run.completed' in stream or 'message.delta' in stream, stream[:200])

status, leave_types = call('GET', base + '/leave-types', token=token)
preset_types = leave_types.get('items', [])
preset_codes = {item.get('code') for item in preset_types}
expected_leave = {'annual', 'sick', 'personal'}
# 预置假期类型随制度扩展；断言核心类型齐备，而不是写死 6 种。
expect('假期类型预置', status == 200 and expected_leave.issubset(preset_codes),
       f'{status} codes={sorted(preset_codes)}')
status, policies = call('GET', base + '/attendance/policies', token=token)
expect('考勤规则预置', status == 200 and len(policies['items']) == 1, f'{status} {policies}')
status, workflows = call('GET', base + '/workflows/templates', token=token)
templates = workflows.get('items', [])
expected_subjects = {'leave_application', 'overtime_application', 'business_trip_application',
                     'attendance_adjustment', 'onboarding_case', 'probation_review', 'offboarding_case'}
actual_subjects = {item.get('code') for item in templates}
# 审批模板随接入审批的域增加；断言关键主题齐备，而不是写死数量。
expect('审批模板预置', status == 200 and expected_subjects.issubset(actual_subjects),
       f'{status} missing={sorted(expected_subjects - actual_subjects)}')

print()
print('failures:', failures)
sys.exit(1 if failures else 0)
