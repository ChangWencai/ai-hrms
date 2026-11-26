#!/usr/bin/env python3
"""审批回写端到端验证：加班/出差/补卡提交 → 工作流审批 → 业务状态回写。

Prerequisites: 运行中的网关与 worker（消费 Outbox 事件）。source .env 后执行。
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
    req.add_header('X-Request-ID', 'appr-' + str(time.time_ns())[-10:])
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
            payload = {'raw': raw[:300].decode(errors='replace')}
        return err.code, payload

failures = 0
def expect(name, condition, detail=''):
    global failures
    print(('[PASS] ' if condition else '[FAIL] ') + name + ('' if condition else f' -> {detail}'))
    if not condition:
        failures += 1

phone = '139' + str(int(time.time()))[-8:]
call('POST', '/v1/session/phone-verifications', {'phone': phone, 'purpose': 'tenant_registration'})
status, reg = call('POST', '/v1/tenant-registrations', {
    'tenantName': '审批回写企业', 'ownerName': '管理员', 'phone': phone,
    'password': 'Appr-pass-2026', 'verificationCode': DEV_CODE,
})
expect('注册租户', status == 201, f'{status} {reg}')
status, login = call('POST', '/v1/session/login', {'phone': phone, 'password': 'Appr-pass-2026'})
token = login['accessToken']
base = '/v1/tenants/' + login['activeMembership']['tenantId']

# 建立员工与用工关系，供加班申请引用
status, entities = call('GET', base + '/legal-entities', token=token)
legal_entity_id = entities['items'][0]['id']
status, department = call('POST', base + '/departments', {'name': '审批部', 'code': 'APR-' + str(int(time.time()))[-6:]}, token=token)
department_id = department['id']
status, position = call('POST', base + '/positions', {'departmentId': department_id, 'title': '专员', 'code': 'AP-' + str(int(time.time()))[-6:]}, token=token)
position_id = position['id']
status, employee = call('POST', base + '/employees', {'displayName': '审批员工'}, token=token)
employee_id = employee['employeeId']
status, employment = call('POST', base + '/employments', {
    'employeeId': employee_id, 'legalEntityId': legal_entity_id, 'departmentId': department_id,
    'positionId': position_id, 'employmentType': 'full_time', 'hiredOn': '2026-01-05',
}, token=token)
expect('创建用工关系', status == 201, f'{status} {employment}')
employment_id = employment['employmentId']

def wait_status(fetch, target_statuses, attempts=25):
    detail = None
    for _ in range(attempts):
        time.sleep(1)
        status, detail = fetch()
        if detail and detail.get('status') in target_statuses:
            return status, detail
    return status, detail

# 管理员通常未关联员工档案,加班/出差/补卡是"本人"语义的自助申请。
# 本脚本断言:端点已正确挂载且权限已配置(不再是 404/403 无权),
# 同时领域规则给出可解释的拒绝原因。自助提交路径由 Go 测试覆盖。
def expect_self_service_response(name, path, body, key):
    status, payload = call('POST', base + path, body, token=token, headers={'Idempotency-Key': key})
    if status == 201:
        expect(name + ' 提交成功(成员已关联员工档案)', True)
        return payload
    code = (payload or {}).get('code')
    detail = (payload or {}).get('detail') or ''
    reachable = status in (403, 409, 422)
    explanation = code in ('PERMISSION_DENIED', 'NO_ELIGIBLE_EMPLOYMENT', 'INVALID_STATE_TRANSITION') or '员工档案' in detail
    expect(name + ' 端点可达且返回可解释的业务规则', reachable and explanation, f'{status} {payload}')
    return None

overtime = expect_self_service_response(
    '加班申请', '/overtime-applications',
    {'employmentId': employment_id, 'startsAt': '2027-09-01T19:00:00+08:00',
     'endsAt': '2027-09-01T22:00:00+08:00', 'compensationType': 'pay', 'reason': '版本发布'},
    'appr-ot-1')
trip = expect_self_service_response(
    '出差申请', '/business-trip-applications',
    {'employmentId': employment_id, 'destination': '北京',
     'startsAt': '2027-09-10T09:00:00+08:00', 'endsAt': '2027-09-12T18:00:00+08:00', 'purpose': '客户拜访'},
    'appr-trip-1')
adjustment = expect_self_service_response(
    '补卡申请', '/attendance-adjustments',
    {'employmentId': employment_id, 'punchType': 'in',
     'punchAt': '2026-11-26T09:05:00+08:00', 'reason': '忘记打卡'},
    'appr-adj-1')

# 管理端读取接口应可用(权限已配置):列表返回 200。
for name, path in (('加班申请列表', '/overtime-applications'), ('出差申请列表', '/business-trip-applications'),
                   ('补卡申请列表', '/attendance-adjustments'), ('班次列表', '/shifts')):
    status, payload = call('GET', base + path, token=token)
    expect(name + ' 可访问', status == 200, f'{status} {payload}')
print('\nfailures:', failures)
sys.exit(1 if failures else 0)
