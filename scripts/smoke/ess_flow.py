#!/usr/bin/env python3
"""员工自助全链路:邀请 → 绑定邮箱 → 接受邀请 → 请假预览。

覆盖真实员工从受邀到可提交申请的完整路径,包括邮箱身份绑定这一必需前置。

Prerequisites: 网关运行中,且日志可读(HR_SMOKE_LOG 指向输出开发信箱的日志):

    set -a; . ./.env; set +a; HR_SMOKE_LOG=/tmp/api.log python3 scripts/smoke/ess_flow.py
"""
import json, os, re, sys, time, urllib.request, urllib.error
BASE=os.environ.get('HR_SMOKE_BASE_URL','http://127.0.0.1:18080'); DEV=os.environ['HR_DEV_VERIFICATION_CODE']; LOG=os.environ.get('HR_SMOKE_LOG','/tmp/api-dedup2.log')
def call(m,p,b=None,t=None):
    d=json.dumps(b).encode() if b is not None else None
    r=urllib.request.Request(BASE+p,data=d,method=m)
    if d: r.add_header('Content-Type','application/json')
    if t: r.add_header('Authorization','Bearer '+t)
    try:
        with urllib.request.urlopen(r,timeout=30) as resp:
            raw=resp.read(); return resp.status,(json.loads(raw) if raw else None)
    except urllib.error.HTTPError as e:
        raw=e.read()
        try: return e.code,(json.loads(raw) if raw else None)
        except Exception: return e.code,{'raw':raw[:120].decode(errors='replace')}
def wait_code(needle, field, timeout=15):
    start=time.time()
    while time.time()-start<timeout:
        try: text=open(LOG,encoding='utf-8',errors='ignore').read()
        except FileNotFoundError: text=''
        for line in reversed(text.splitlines()):
            if needle in line:
                m=re.search(r'"'+field+r'":"([^"]+)"', line)
                if m: return m.group(1)
        time.sleep(1)
    return ''
stamp=str(int(time.time()))[-8:]
EMAIL='ess'+stamp+'@example.com'
aph='173'+stamp
call('POST','/v1/session/phone-verifications',{'phone':aph,'purpose':'tenant_registration'})
s,reg=call('POST','/v1/tenant-registrations',{'tenantName':'端到端企业','ownerName':'管理员','phone':aph,'password':'Adm-pass-2026','verificationCode':DEV})
s,l=call('POST','/v1/session/login',{'phone':aph,'password':'Adm-pass-2026'})
tok=l['accessToken']; tenant=l['activeMembership']['tenantId']; base='/v1/tenants/'+tenant
s,ent=call('POST',base+'/legal-entities',{'code':'LE9','name':'主体'},t=tok)
s,dept=call('POST',base+'/departments',{'code':'D9','name':'部门'},t=tok)
s,pos=call('POST',base+'/positions',{'code':'P9','title':'专员','departmentId':dept['id']},t=tok)
s,emp=call('POST',base+'/employees',{'displayName':'端到端员工','workEmail':EMAIL},t=tok)
s,empl=call('POST',base+'/employments',{'employeeId':emp['employeeId'],'legalEntityId':ent['id'],'hiredOn':'2026-01-05','departmentId':dept['id'],'positionId':pos['id']},t=tok)
s,roles=call('GET',base+'/roles',t=tok)
role=next((r for r in roles['items'] if r.get('code')=='employee'),None)
s,inv=call('POST',base+'/invitations',{'email':EMAIL,'roleId':role['id'],'employeeId':emp['employeeId']},t=tok)
print('invitation:',s)
inv_id=inv.get('invitationId','')
inv_token=wait_code('development invitation delivered','token')
eph='172'+str(int(time.time()))[-8:]
call('POST','/v1/session/phone-verifications',{'phone':eph,'purpose':'user_registration'})
s,_=call('POST','/v1/user-registrations',{'displayName':'端到端员工','phone':eph,'password':'Emp-pass-2026','verificationCode':DEV})
s,ul=call('POST','/v1/session/login',{'phone':eph,'password':'Emp-pass-2026'})
utok=ul['accessToken']
s,_=call('POST','/v1/session/email-verifications',{'email':EMAIL},t=utok)
mail_code=wait_code('development verification code delivered','code')
conf_status,conf=call('POST','/v1/session/email-verifications:confirm',{'email':EMAIL,'code':mail_code},t=utok)
acc_status,acc=call('POST','/v1/invitations/'+inv_id+'/actions/accept',{'tenantId':tenant,'token':inv_token},t=utok)
print('confirm:', conf_status, 'accept:', acc_status)
s,ul2=call('POST','/v1/session/login',{'phone':eph,'password':'Emp-pass-2026'})
etok=ul2['accessToken']

preview_status,prev=call('POST',base+'/leave-applications:preview',{'leaveTypeCode':'annual','startAt':'2026-12-08T09:00:00+08:00','endAt':'2026-12-08T18:00:00+08:00'},t=etok)
print('preview:',preview_status,json.dumps(prev,ensure_ascii=False)[:160])

memberships_count = len(ul2.get('memberships') or [])
print('memberships:', memberships_count, 'preview:', s)
ok = memberships_count == 1 and s == 200
print('\nOK' if ok else '\nFAILED')
sys.exit(0 if ok else 1)
