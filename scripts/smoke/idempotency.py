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
expect('并发重复请求不返回服务端错误', all(status in (200, 201, 409) for status in statuses), f'statuses={statuses}')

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


# --- 通用幂等中间件（第 54–56 轮）：跨端点验证重放与隔离 ---

def call_with_headers(method, path, body=None, token=None, headers=None):
    url = BASE + path
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method)
    if data is not None:
        req.add_header('Content-Type', 'application/json')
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

suffix = str(time.time_ns())[-8:]
generic_key = 'generic-' + suffix
base_code = 'gkb' + suffix
first_status, first_body, first_headers = call_with_headers('POST', base + '/knowledge/bases', {
    'code': base_code, 'name': '通用幂等知识库',
}, token=token, headers={'Idempotency-Key': generic_key})
expect('通用中间件：首次创建知识库', first_status == 201, f'{first_status} {first_body}')
expect('通用中间件：首次不标记重放', first_headers.get('Idempotent-Replayed') is None, str(first_headers.get('Idempotent-Replayed')))

second_status, second_body, second_headers = call_with_headers('POST', base + '/knowledge/bases', {
    'code': base_code, 'name': '通用幂等知识库',
}, token=token, headers={'Idempotency-Key': generic_key})
expect('通用中间件：重试返回同一资源', second_status == 201 and (second_body or {}).get('baseId') == (first_body or {}).get('baseId'), f'{second_status} {second_body}')
expect('通用中间件：重试带 Idempotent-Replayed 响应头', second_headers.get('Idempotent-Replayed') == 'true', str(second_headers.get('Idempotent-Replayed')))

status, listed = call('GET', base + '/knowledge/bases', token=token)
same_code = [item for item in (listed or {}).get('items', []) if item.get('code') == base_code]
expect('通用中间件：同代码知识库只有一条', len(same_code) == 1, f'count={len(same_code)}')

# 同一个键用于不同端点必须各自生效，不能跨端点重放
cross_key = 'cross-' + suffix
status_a, body_a, _ = call_with_headers('POST', base + '/knowledge/bases', {
    'code': 'ckb' + suffix, 'name': '跨端点知识库',
}, token=token, headers={'Idempotency-Key': cross_key})
status_b, body_b, _ = call_with_headers('POST', base + '/leave-types', {
    'code': 'clt' + suffix, 'name': '跨端点假种', 'unitCode': 'day', 'paid': True,
}, token=token, headers={'Idempotency-Key': cross_key})
expect('同键跨端点：两个端点各自创建', status_a == 201 and status_b == 201 and body_a != body_b, f'{status_a}/{status_b}')

# 4xx 也应被记录并重放，避免客户端拿到不同的校验结果
error_key = 'err-' + suffix
error_body = {'code': 'UPPER', 'name': '非法代码', 'unitCode': 'day'}
first_error, first_error_body, _ = call_with_headers('POST', base + '/leave-types', error_body, token=token, headers={'Idempotency-Key': error_key})
second_error, second_error_body, second_error_headers = call_with_headers('POST', base + '/leave-types', error_body, token=token, headers={'Idempotency-Key': error_key})
expect('4xx 被记录并重放', first_error == 422 and second_error == 422 and second_error_headers.get('Idempotent-Replayed') == 'true',
       f'{first_error}/{second_error} replayed={second_error_headers.get("Idempotent-Replayed")}')
expect('4xx 重放保持同一错误码', (first_error_body or {}).get('code') == (second_error_body or {}).get('code'),
       f'{(first_error_body or {}).get("code")} vs {(second_error_body or {}).get("code")}')

print('\nfailures:', failures)
sys.exit(1 if failures else 0)
