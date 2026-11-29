#!/usr/bin/env python3
"""业务链路深度验证：招聘→入职、绩效评价、薪酬核算审批。

Prerequisites: running gateway with development mail logging; source .env first.
Set HR_SMOKE_LOG to the gateway log path (default: /tmp/api.log).
"""
import json, os, sys, time, urllib.request, urllib.error
from pathlib import Path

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
    req.add_header('X-Request-ID', 'biz-' + str(time.time_ns())[-10:])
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

def wait_for(check, message, timeout=15):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        value = check()
        if value is not None:
            return value
        time.sleep(0.25)
    raise SystemExit(message)


def mail_value(email, message, field):
    log_path = Path(os.environ.get('HR_SMOKE_LOG', '/tmp/api.log'))

    def read_value():
        try:
            lines = log_path.read_text(errors='replace').splitlines()
        except FileNotFoundError:
            return None
        for line in reversed(lines):
            if email not in line or message not in line:
                continue
            try:
                record = json.loads(line)
            except json.JSONDecodeError:
                continue
            if record.get('email') == email and record.get(field):
                return record[field]
        return None

    return wait_for(read_value, f'Missing {message} in HR_SMOKE_LOG ({log_path})')


failures = 0
def expect(name, condition, detail=''):
    global failures
    print(('[PASS] ' if condition else '[FAIL] ') + name + ('' if condition else f' -> {detail}'))
    if not condition:
        failures += 1

phone = '132' + str(int(time.time()))[-8:]
call('POST', '/v1/session/phone-verifications', {'phone': phone, 'purpose': 'tenant_registration'})
status, reg = call('POST', '/v1/tenant-registrations', {
    'tenantName': '业务链路企业', 'ownerName': '管理员', 'phone': phone,
    'password': 'Biz-pass-2026', 'verificationCode': DEV_CODE,
})
expect('注册租户', status == 201, f'{status} {reg}')
status, login = call('POST', '/v1/session/login', {'phone': phone, 'password': 'Biz-pass-2026'})
token = login['accessToken']
base = '/v1/tenants/' + login['activeMembership']['tenantId']
membership_id = login['activeMembership']['membershipId']

status, entities = call('GET', base + '/legal-entities', token=token)
legal_entity_id = entities['items'][0]['id']
status, department = call('POST', base + '/departments', {'name': '业务部门', 'code': 'BIZ-' + str(int(time.time()))[-6:]}, token=token)
expect('创建部门', status == 201, f'{status} {department}')
department_id = department['id']
status, position = call('POST', base + '/positions', {'departmentId': department_id, 'title': '工程师', 'code': 'POS-' + str(int(time.time()))[-6:]}, token=token)
expect('创建岗位', status == 201, f'{status} {position}')
position_id = position['id']

def create_employment(name):
    status, employee = call('POST', base + '/employees', {'displayName': name}, token=token)
    if status != 201:
        return None, status, employee
    status, employment = call('POST', base + '/employments', {
        'employeeId': employee['employeeId'], 'legalEntityId': legal_entity_id,
        'departmentId': department_id, 'positionId': position_id,
        'employmentType': 'full_time', 'hiredOn': '2026-01-05',
    }, token=token)
    if status != 201:
        return None, status, employment
    return employment['employmentId'], status, employment

employment_id, status, detail = create_employment('张三')
expect('创建员工与用工关系', employment_id is not None, f'{status} {detail}')

# ---------- 招聘 → Offer → 入职 ----------
status, requisition = call('POST', base + '/requisitions', {
    'departmentId': department_id, 'positionId': position_id, 'headcount': 1,
}, token=token)
expect('创建招聘需求', status == 201, f'{status} {requisition}')
call('POST', base + '/requisitions/' + requisition['requisitionId'] + '/actions/submit', {}, token=token)
status, candidate = call('POST', base + '/candidates', {'fullName': '李四', 'phone': '13800009999'}, token=token)
expect('登记候选人', status == 201, f'{status} {candidate}')
status, application = call('POST', base + '/applications', {
    'candidateId': candidate['candidateId'], 'requisitionId': requisition['requisitionId'],
}, token=token)
expect('创建申请', status == 201, f'{status} {application}')
application_id = application['applicationId']

# 申请需要逐阶段推进到 offer:applied → screening → interview → offer
for stage in ('screening', 'interview', 'offer'):
    status, advanced = call('POST', base + '/applications/' + application_id + '/actions/advance', {'stage': stage}, token=token)
    expect('申请推进到 ' + stage, status == 200, f'{status} {advanced}')

status, offer = call('POST', base + '/applications/' + application_id + '/offers', {
    'compensation': '25000', 'currency': 'CNY', 'expiresAt': '2027-12-31',
}, token=token)
expect('创建 Offer', status == 201, f'{status} {offer}')
offer_actions = base + '/offers/' + offer['offerId'] + '/actions/'
status, _ = call('POST', offer_actions + 'issue', {}, token=token)
expect('未审批不能发放 Offer', status == 409, status)

# Provision an independent HR approver through the development mailbox.
status, roles = call('GET', base + '/roles', token=token)
approver_role = next(role for role in roles['items'] if role['code'] == 'hr_admin')
approver_email = f'offer-approver-{time.time_ns()}@example.com'
status, invitation = call('POST', base + '/invitations', {
    'email': approver_email, 'roleId': approver_role['id'],
}, token=token)
expect('邀请独立审批人', status == 201, f'{status} {invitation}')
invitation_token = mail_value(approver_email, 'development invitation delivered', 'token')
approver_phone = '133' + phone[3:]
call('POST', '/v1/session/phone-verifications', {'phone': approver_phone, 'purpose': 'user_registration'})
status, _ = call('POST', '/v1/user-registrations', {
    'displayName': 'Offer 审批人', 'phone': approver_phone,
    'password': 'Biz-pass-2026', 'verificationCode': DEV_CODE,
})
expect('注册审批人', status == 201, status)
status, approver_login = call('POST', '/v1/session/login', {'phone': approver_phone, 'password': 'Biz-pass-2026'})
approver_login_token = approver_login['accessToken']
status, _ = call('POST', '/v1/session/email-verifications', {'email': approver_email}, token=approver_login_token)
expect('请求审批人邮箱验证码', status == 202, status)
mail_code = mail_value(approver_email, 'development verification code delivered', 'code')
status, _ = call('POST', '/v1/session/email-verifications:confirm', {'email': approver_email, 'code': mail_code}, token=approver_login_token)
expect('确认审批人邮箱', status in (200, 204), status)
status, approver = call('POST', '/v1/invitations/' + invitation['invitationId'] + '/actions/accept', {
    'tenantId': login['activeMembership']['tenantId'], 'token': invitation_token,
}, token=approver_login_token)
expect('审批人加入租户', status == 200, status)
approver_token = approver['accessToken']

status, pending = call('POST', offer_actions + 'submit', {}, token=token)
expect('提交 Offer 审批', status == 200 and pending.get('status') == 'pending_approval', f'{status} {pending}')
status, tasks = call('GET', base + '/workflows/tasks', token=approver_token)
task = next(task for task in tasks['items'] if task['instanceId'] == pending['workflowInstanceId'])
status, decision = call('POST', base + '/workflows/tasks/' + task['taskId'] + '/actions/act', {
    'actionCode': 'approve',
}, token=approver_token)
expect('独立审批人批准 Offer', status == 200 and decision.get('status') == 'approved', f'{status} {decision}')


def issue_approved_offer():
    status, result = call('POST', offer_actions + 'issue', {}, token=token)
    return None if status == 409 else (status, result)


status, issued = wait_for(issue_approved_offer, 'Offer approval was not applied')
expect('发放 Offer', status == 200, f'{status} {issued}')
status, accepted = call('POST', offer_actions + 'respond', {'accepted': True}, token=token)
expect('候选人接受 Offer', status == 200 and accepted.get('status') == 'accepted', f'{status} {accepted}')


def onboarding_created():
    status, cases = call('GET', base + '/onboarding-cases', token=token)
    return cases['items'] if status == 200 and cases['items'] else None


expect('生成入职单据', bool(wait_for(onboarding_created, 'Offer onboarding was not delivered')))

# ---------- 薪酬：结构 → 档案 → 核算 → 审批 ----------
status, structure = call('POST', base + '/payroll/pay-structures', {
    'code': 'STD', 'name': '标准薪酬', 'effectiveFrom': '2026-01-01',
}, token=token)
expect('创建薪酬结构', status == 201, f'{status} {structure}')
structure_id = structure['structureId'] if structure and 'structureId' in structure else (structure or {}).get('payStructureId')
status, activated = call('POST', base + '/payroll/pay-structures/' + structure_id + '/actions/activate', {}, token=token)
expect('启用薪酬结构', status == 200, f'{status} {activated}')
status, compensation = call('POST', base + '/payroll/compensation-records', {
    'employmentId': employment_id, 'structureId': structure_id,
    'components': [{'code': 'base', 'name': '基本工资', 'type': 'earning', 'amount': '20000'}],
    'currency': 'CNY', 'validFrom': '2026-01-01',
}, token=token)
expect('创建薪酬档案', status == 201, f'{status} {compensation}')
status, period = call('POST', base + '/payroll/periods', {'year': 2026, 'month': 6}, token=token)
expect('开启薪酬月', status == 201, f'{status} {period}')
status, run = call('POST', base + '/payroll/periods/' + period['periodId'] + '/actions/run', {}, token=token)
expect('执行核算', status == 201, f'{status} {run}')
if status == 201:
    expect('核算含员工明细', run.get('employeeCount', 0) >= 1, json.dumps(run)[:300])
    status, approved = call('POST', base + '/payroll/runs/' + run['runId'] + '/actions/approve', {}, token=token)
    expect('审批核算', status == 200, f'{status} {approved}')

# ---------- 绩效：模板 → 周期 → 评价 → 提交 ----------
status, template = call('POST', base + '/performance/templates', {
    'code': 'ENG', 'name': '工程模板',
    'sections': [{'code': 'delivery', 'title': '交付', 'sectionType': 'rating', 'weight': 1}],
}, token=token)
expect('创建绩效模板', status == 201, f'{status} {template}')
template_id = (template or {}).get('templateId')
status, cycle = call('POST', base + '/performance/cycles', {
    'code': '2026H2', 'name': '2026 下半年', 'cycleType': 'half_yearly',
    'startsOn': '2026-07-01', 'endsOn': '2026-12-31',
}, token=token)
expect('创建绩效周期', status == 201, f'{status} {cycle}')
cycle_id = (cycle or {}).get('cycleId')
status, opened = call('POST', base + '/performance/cycles/' + cycle_id + '/actions/open', {}, token=token)
expect('开启绩效周期', status == 200, f'{status} {opened}')
status, review = call('POST', base + '/performance/reviews', {
    'cycleId': cycle_id, 'templateId': template_id, 'subjectEmploymentId': employment_id,
    'reviewerMembershipId': membership_id, 'reviewType': 'manager',
}, token=token)
expect('创建绩效评价', status == 201, f'{status} {review}')
if status == 201:
    review_id = review['reviewId']
    status, submitted = call('POST', base + '/performance/reviews/' + review_id + '/actions/submit', {
        'overallRating': 'A',
        'narrative': '交付优秀，协作良好',
        'ratings': [{'sectionId': review['ratings'][0]['sectionId'], 'rating': 'A', 'comments': '交付优秀'}],
    }, token=token)
    expect('提交绩效评价', status == 200, f'{status} {submitted}')
    if status == 200:
        expect('评价已含等级', submitted.get('overallRating') is not None, json.dumps(submitted)[:300])


# 离职办理:创建与提交(审批链路另由 smoke-approval 覆盖)
status, offboarding = call('POST', base + '/offboarding-cases', {
    'employmentId': employment_id,
    'requestedLastDay': '2026-09-30',
    'reasonCode': 'personal',
    'reason': '个人原因离职',
}, token=token)
expect('创建离职办理', status == 201, f'{status} {offboarding}')
if status == 201:
    offboarding_id = offboarding['caseId']
    status, submitted = call('POST', base + '/offboarding-cases/' + offboarding_id + '/actions/submit', {}, token=token)
    expect('提交离职办理', status == 200, f'{status} {submitted}')
    if status == 200:
        case_status = submitted.get('status')
        expect('离职办理进入审批或记录启动原因', case_status in ('submitted', 'pending_approval', 'blocked'), f'status={case_status}')

print('\nfailures:', failures)
sys.exit(1 if failures else 0)
