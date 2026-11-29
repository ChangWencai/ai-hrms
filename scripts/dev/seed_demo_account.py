#!/usr/bin/env python3
"""在真实后端创建一个固定的演示账号,供本地联调使用。

与 smoke.py 相同的注册链路:发码 → 建企业 → 登录验证。验证码取自环境变量
HR_DEV_VERIFICATION_CODE(make seed-demo 会从 .env 注入),脚本不打印它。
账号已存在时只做登录校验,不重复建企业。
"""

import json
import os
import sys
import urllib.error
import urllib.request

BASE = os.environ.get("HR_SMOKE_BASE_URL", "http://127.0.0.1:18080")
CODE = os.environ.get("HR_DEV_VERIFICATION_CODE", "")
ACCOUNT = {
    "phone": "13800000000",
    "password": "aihr-demo-2026",
    "tenantName": "演示企业",
    "ownerName": "演示管理员",
}


def call(method: str, path: str, body=None):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(BASE + path, data=data, method=method)
    if data is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=15) as resp:
            raw = resp.read()
            return resp.status, (json.loads(raw) if raw else None)
    except urllib.error.HTTPError as err:
        raw = err.read()
        try:
            payload = json.loads(raw) if raw else None
        except Exception:
            payload = {"raw": raw[:200].decode(errors="replace")}
        return err.code, payload


def login():
    return call("POST", "/v1/session/login", {"phone": ACCOUNT["phone"], "password": ACCOUNT["password"]})


def main() -> int:
    if not CODE:
        print("HR_DEV_VERIFICATION_CODE 未设置;请用 make seed-demo 运行", file=sys.stderr)
        return 2

    status, _ = login()
    if status == 200:
        print(f"账号已存在且可登录:{ACCOUNT['phone']}")
        return 0

    call("POST", "/v1/session/phone-verifications",
         {"phone": ACCOUNT["phone"], "purpose": "tenant_registration"})
    status, body = call("POST", "/v1/tenant-registrations", {
        "tenantName": ACCOUNT["tenantName"],
        "ownerName": ACCOUNT["ownerName"],
        "phone": ACCOUNT["phone"],
        "password": ACCOUNT["password"],
        "verificationCode": CODE,
    })
    if status not in (200, 201):
        print(f"注册失败:{status} {json.dumps(body, ensure_ascii=False)[:300]}", file=sys.stderr)
        return 1

    status, _ = login()
    if status != 200:
        print(f"账号已创建但登录失败:{status}", file=sys.stderr)
        return 1
    print(f"已创建演示账号:{ACCOUNT['phone']} / {ACCOUNT['password']}(企业:{ACCOUNT['tenantName']})")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
