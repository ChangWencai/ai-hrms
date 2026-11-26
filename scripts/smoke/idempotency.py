#!/usr/bin/env python3
"""幂等检查：并发同键只产生一个资源、顺序重试重放、同键不同请求体被拒绝。

Prerequisites: a running gateway. Source the repository .env first:

    set -a; . ./.env; set +a; python3 scripts/smoke/idempotency.py
"""
import json, os, sys, time, urllib.request, urllib.error
from concurrent.futures import ThreadPoolExecutor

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
    req.add_header('X-Request-ID', 'conc-' + str(time.time_ns())[-10:])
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

phone = '136' + str(int(time.time()))[-8:]
call('POST', '/v1/session/phone-verifications', {'phone': phone, 'purpose': 'tenant_registration'})
status, reg = call('POST', '/v1/tenant-registrations', {
    'tenantName': '幂等并发企业', 'ownerName': '管理员', 'phone': phone,
    'password': 'Idem-pass-2026', 'verificationCode': DEV_CODE,
})
expect('注册租户', status == 201, f'{status} {reg}')
status, login = call('POST', '/v1/session/login', {'phone': phone, 'password': 'Idem-pass-2026'})
token = login['accessToken']
base = '/v1/tenants/' + login['activeMembership']['tenantId']
status, department = call('POST', base + '/departments', {'name': '幂等部门', 'code': 'IDEM-' + str(int(time.time()))[-6:]}, token=token)
expect('创建部门', status == 201, f'{status} {department}')
department_id = department['id']

idem = 'idem-conc-' + str(time.time_ns())
def create(index):
    return call('POST', base + '/requisitions', {
        'departmentId': department_id, 'headcount': 2, 'requirements': '并发幂等',
    }, token=token, headers={'Idempotency-Key': idem})

with ThreadPoolExecutor(max_workers=5) as pool:
    results = list(pool.map(create, range(5)))
ids = {body.get('requisitionId') for status, body in results if status in (200, 201) and body}
statuses = [r[0] for r in results]
expect('并发相同幂等键只产生一个需求', len(ids) == 1, f'ids={ids} statuses={statuses}')

# 顺序重试同样应重放
status, replay = call('POST', base + '/requisitions', {
    'departmentId': department_id, 'headcount': 2, 'requirements': '并发幂等',
}, token=token, headers={'Idempotency-Key': idem})
expect('顺序重试返回同一资源', status in (200, 201) and replay.get('requisitionId') in ids, f'{status} {replay}')

# 同一键不同内容应被拒绝
status, reused = call('POST', base + '/requisitions', {
    'departmentId': department_id, 'headcount': 9, 'requirements': '不同内容',
}, token=token, headers={'Idempotency-Key': idem})
expect('同键不同内容被拒绝', status == 409, f'{status} {reused}')

print('\nfailures:', failures)
sys.exit(1 if failures else 0)
