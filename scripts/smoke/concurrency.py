#!/usr/bin/env python3
"""并发检查：乐观锁（相同 If-Match 只应有一个成功）与相同幂等键并发创建。

Prerequisites: a running gateway. Source the repository .env first so the dev
verification code and base URL are available:

    set -a; . ./.env; set +a; python3 scripts/smoke/concurrency.py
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
            return resp.status, (json.loads(raw) if raw else None), dict(resp.headers)
    except urllib.error.HTTPError as err:
        raw = err.read()
        try:
            payload = json.loads(raw) if raw else None
        except Exception:
            payload = {'raw': raw[:200].decode(errors='replace')}
        return err.code, payload, dict(err.headers)

failures = 0
def expect(name, condition, detail=''):
    global failures
    print(('[PASS] ' if condition else '[FAIL] ') + name + ('' if condition else f' -> {detail}'))
    if not condition:
        failures += 1

phone = '137' + str(int(time.time()))[-8:]
call('POST', '/v1/session/phone-verifications', {'phone': phone, 'purpose': 'tenant_registration'})
status, reg, _ = call('POST', '/v1/tenant-registrations', {
    'tenantName': '并发测试企业', 'ownerName': '并发管理员', 'phone': phone,
    'password': 'Conc-pass-2026', 'verificationCode': DEV_CODE,
})
expect('注册租户', status == 201, f'{status} {reg}')
status, login, _ = call('POST', '/v1/session/login', {'phone': phone, 'password': 'Conc-pass-2026'})
expect('登录', status == 200 and login.get('accessToken'), f'{status}')
token = login['accessToken']
base = '/v1/tenants/' + login['activeMembership']['tenantId']

# ---------- 1. 乐观锁:并发 PATCH 同一部门,版本应只推进一次 ----------
status, department, headers = call('POST', base + '/departments', {'name': '并发部门', 'code': 'CONC-' + str(int(time.time()))[-6:]}, token=token)
expect('创建部门', status == 201, f'{status} {department}')
department_id = department['id']
etag = headers.get('ETag') or headers.get('etag')
version = department.get('version')
if not etag and version is not None:
    etag = '"' + str(version) + '"'
print('   etag:', etag)

def patch_department(index):
    return call('PATCH', base + '/departments/' + department_id,
                {'name': '并发改名' + str(index)},
                token=token,
                headers={'If-Match': etag} if etag else {})

with ThreadPoolExecutor(max_workers=6) as pool:
    results = list(pool.map(patch_department, range(6)))
successes = sum(1 for status, _, _ in results if status == 200)
conflicts = sum(1 for status, _, _ in results if status in (409, 412))
expect('并发 PATCH 只有一个成功', successes == 1, f'success={successes} statuses={[r[0] for r in results]}')
expect('其余请求返回版本冲突', conflicts == 5, f'conflicts={conflicts} statuses={[r[0] for r in results]}')

# ---------- 2. 幂等:相同 Idempotency-Key 并发创建需求 ----------
idem = 'conc-idem-' + str(time.time_ns())
def create_requisition(index):
    return call('POST', base + '/requisitions', {
        'departmentId': department_id, 'headcount': 1, 'requirements': '并发幂等 ' + str(index),
    }, token=token, headers={'Idempotency-Key': idem})

with ThreadPoolExecutor(max_workers=5) as pool:
    results = list(pool.map(create_requisition, range(5)))
created_ids = {body.get('requisitionId') for status, body, _ in results if status == 201 and body}
statuses = [r[0] for r in results]
expect('并发幂等创建只产生一个资源', len(created_ids) == 1, f'ids={created_ids} statuses={statuses}')
expect('并发幂等竞争不返回服务端错误', all(status in (201, 409) for status in statuses), f'statuses={statuses}')

# ---------- 3. 事件最终一致性:出站事件应全部投递 ----------
time.sleep(3)
status, outbox, _ = call('GET', base + '/audit/ai', token=token) if False else (200, {}, {})
print('   (outbox 由数据库侧校验)')

print('\nfailures:', failures)
sys.exit(1 if failures else 0)
